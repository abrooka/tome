# SQLite 表结构

TOME 使用由同一套 schema 构建的 SQLite 数据库：

- **仓库数据库**（`repo.db`）—— 权威元数据。本地模式下位于存储层，客户端直接打开它；
  服务端模式下由服务端持有。
- **本地仓库缓存**（`.tome/repo.db`）—— 仅服务端模式：从服务端获取的仓库表。
- **工作数据库**（`.tome/meta.db`）—— 单个工作副本的本地状态：状态索引、检出日志、
  对象缓存、待上传。

本地缓存中的仓库表可能为空或不完整（例如尚未拉取的提交），因此**没有外键**；
引用规则由代码和服务端保证。工作状态表在仓库数据库中不使用。

## 约定

- 使用 `STRICT` 表；SQLite 3.37 或更新版本。
- 哈希为 `TEXT` 中的小写十六进制 SHA-256（64 个字符）。二进制编码可以在之后通过
  schema 迁移引入。
- 时间为 `INTEGER` 中的 Unix epoch 纳秒（UTC）。规范化元数据对象使用带纳秒的
  RFC 3339；转换在代码中进行。
- 路径为 NFC 的 UTF-8，使用 `/` 分隔。`path_fold` 是在 Go 中计算的 NFC 大小写折叠
  路径；它防止仅大小写不同的冲突，这类冲突在 Windows 或 macOS 上无法检出。
- 同一 schema 版本通过 `PRAGMA user_version` 跟踪；迁移只向前。

数据库打开时的 pragma：

```sql
PRAGMA journal_mode = WAL;
PRAGMA synchronous = NORMAL;
PRAGMA foreign_keys = OFF;
PRAGMA busy_timeout = 5000;
PRAGMA application_id = 0x544F4D45;  -- "TOME"
PRAGMA user_version = 3;  -- 最新的内置迁移
```

WAL 需要本地文件系统。不支持把仓库数据库放在不可靠的网络共享上；这种情况请使用服务端
模式。

## 仓库表

```sql
CREATE TABLE repo (
    id              INTEGER PRIMARY KEY CHECK (id = 1),
    repo_id         TEXT NOT NULL,             -- random UUID, stable identity
    hash_algo       TEXT NOT NULL DEFAULT 'sha256',
    chunker         TEXT NOT NULL DEFAULT 'fixed',
    chunk_threshold INTEGER NOT NULL,          -- bytes
    chunk_size      INTEGER NOT NULL,          -- bytes
    format_version  INTEGER NOT NULL,
    created_at_ns   INTEGER NOT NULL
) STRICT;

-- Branch pointers. In server mode a client's refs track local heads;
-- the server's refs are authoritative.
CREATE TABLE refs (
    name          TEXT PRIMARY KEY,            -- branch name, e.g. 'main'
    commit_hash   TEXT NOT NULL,
    rev           INTEGER NOT NULL DEFAULT 0 CHECK (rev >= 0),
    updated_at_ns INTEGER NOT NULL,
    updated_by    TEXT
) STRICT, WITHOUT ROWID;

CREATE TABLE commits (
    hash           TEXT PRIMARY KEY,
    parent_hash    TEXT,                       -- NULL for the root commit
    manifest_hash  TEXT NOT NULL,
    author_name    TEXT NOT NULL,
    author_email   TEXT,
    message        TEXT NOT NULL,
    created_at_ns  INTEGER NOT NULL,           -- author timestamp
    received_at_ns INTEGER NOT NULL            -- when this database received it
) STRICT;

CREATE INDEX commits_parent   ON commits(parent_hash);
CREATE INDEX commits_created  ON commits(created_at_ns);
CREATE INDEX commits_manifest ON commits(manifest_hash);
CREATE INDEX commits_received ON commits(received_at_ns);

CREATE TABLE manifests (
    hash        TEXT PRIMARY KEY,
    entry_count INTEGER NOT NULL
) STRICT;

-- One row per file in one manifest. Manifests are deduplicated: commits that
-- contain the same snapshot share a manifest hash.
CREATE TABLE manifest_entries (
    manifest_hash TEXT NOT NULL,
    path          TEXT NOT NULL,
    path_fold     TEXT NOT NULL,
    file_hash     TEXT NOT NULL,               -- whole-file SHA-256
    size          INTEGER NOT NULL,
    mtime_ns      INTEGER,                     -- NULL when unknown
    mode          INTEGER NOT NULL DEFAULT 420,
    PRIMARY KEY (manifest_hash, path),
    UNIQUE (manifest_hash, path_fold)
) STRICT, WITHOUT ROWID;

CREATE INDEX manifest_entries_path ON manifest_entries(path);
CREATE INDEX manifest_entries_file ON manifest_entries(file_hash);

-- Content identity of every file. Chunk metadata is recorded here so that
-- whole files and chunked files share one identity space.
CREATE TABLE files (
    file_hash   TEXT PRIMARY KEY,
    size        INTEGER NOT NULL,
    layout      TEXT NOT NULL CHECK (layout IN ('whole', 'chunked')),
    chunker     TEXT,                          -- NULL for whole files
    chunk_size  INTEGER,                       -- NULL for whole files
    chunk_count INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE TABLE file_chunks (
    file_hash  TEXT NOT NULL,
    seq        INTEGER NOT NULL,               -- 0-based, contiguous
    chunk_hash TEXT NOT NULL,
    chunk_size INTEGER NOT NULL,
    PRIMARY KEY (file_hash, seq)
) STRICT, WITHOUT ROWID;

CREATE INDEX file_chunks_hash ON file_chunks(chunk_hash);
```

### 说明

- `commits` 没有分支列。分支是指针；rebase 会重写提交哈希而不触碰清单。
- `received_at_ns` 是元数据到达本数据库的时间，而不是提交创作时间。服务端会清理
  没有引用可达、且该时间早于垃圾回收宽限期的提交。
- `refs.rev` 是比较并交换的版本号。本地模式在事务中更新它；服务端模式在服务端执行
  同样的检查。
- `manifests` 和 `manifest_entries` 由具有相同快照的每个提交共享，因此行数增长取决于
  不同的快照，而不是提交数量。
- `files` 对两种布局都存在：整文件有 `layout = 'whole'` 且没有 `file_chunks` 行，
  因此其对象由 `file_hash` 寻址。分块文件有 `chunker`、`chunk_size`，其有序分块位于
  `file_chunks`。整文件哈希始终标识文件；分块列表是存储的实现细节。
- `manifest_entries.size` 镜像规范化清单；`files.size` 是内容的权威大小。两者必须一致。
- `mode` 存储 POSIX 权限位；Windows 使用默认的 `0644`。

## 工作状态表

这些表只存在于工作数据库中。服务端模式下，客户端在 `.tome/repo.db` 中保留仓库表，
作为服务端状态的缓存。

```sql
-- Stat cache. A file is unchanged only when the whole signature matches.
CREATE TABLE work_index (
    path          TEXT PRIMARY KEY,
    path_fold     TEXT NOT NULL,
    size          INTEGER NOT NULL,
    mtime_ns      INTEGER,
    ctime_ns      INTEGER,                     -- POSIX ctime / Windows ChangeTime
    file_id       TEXT,                        -- "dev:ino" or "volume:fileid"
    mode          INTEGER NOT NULL,
    file_hash     TEXT NOT NULL,
    indexed_at_ns INTEGER NOT NULL             -- when this signature was recorded
) STRICT;

CREATE INDEX work_index_fold ON work_index(path_fold);

-- The commit the work tree last matched. Empty before the first commit.
CREATE TABLE checkout_state (
    id            INTEGER PRIMARY KEY CHECK (id = 1),
    commit_hash   TEXT NOT NULL,
    updated_at_ns INTEGER NOT NULL
) STRICT;

-- Cached view of the server's refs. Unused in local mode.
CREATE TABLE upstream_refs (
    name          TEXT PRIMARY KEY,
    commit_hash   TEXT NOT NULL,
    rev           INTEGER NOT NULL CHECK (rev >= 0),
    fetched_at_ns INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

-- Resumable checkout runs.
CREATE TABLE checkouts (
    id             TEXT PRIMARY KEY,           -- UUID
    target_commit  TEXT NOT NULL,
    state          TEXT NOT NULL CHECK (state IN ('running', 'done', 'failed', 'aborted')),
    started_at_ns  INTEGER NOT NULL,
    finished_at_ns INTEGER
) STRICT;

CREATE TABLE checkout_ops (
    id            TEXT PRIMARY KEY,            -- UUID
    checkout_id   TEXT NOT NULL,
    seq           INTEGER NOT NULL,
    path          TEXT NOT NULL,
    action        TEXT NOT NULL CHECK (action IN ('write', 'delete')),
    file_hash     TEXT,
    temp_path     TEXT,
    state         TEXT NOT NULL CHECK (state IN ('pending', 'done', 'failed')),
    error         TEXT,
    updated_at_ns INTEGER NOT NULL,
    UNIQUE (checkout_id, seq)
) STRICT;

CREATE INDEX checkout_ops_pending ON checkout_ops(checkout_id, state);

-- Local immutable object cache, evicted by LRU or gc.
CREATE TABLE local_objects (
    hash         TEXT PRIMARY KEY,
    size         INTEGER NOT NULL,
    last_used_ns INTEGER NOT NULL
) STRICT;

CREATE INDEX local_objects_lru ON local_objects(last_used_ns);

-- Multipart uploads that can be resumed on backends that support them.
CREATE TABLE pending_uploads (
    id            TEXT PRIMARY KEY,            -- UUID
    object_hash   TEXT NOT NULL,
    backend       TEXT NOT NULL,
    upload_id     TEXT NOT NULL,
    created_at_ns INTEGER NOT NULL,
    updated_at_ns INTEGER NOT NULL
) STRICT;

INSERT INTO repo (id, repo_id, chunk_threshold, chunk_size, format_version, created_at_ns)
VALUES (1, lower(hex(randomblob(16))), 67108864, 8388608, 1, unixepoch() * 1000000000);
```

### 说明

- `work_index` 是可丢弃的：可以通过扫描工作树并哈希文件来重建。
- `ctime_ns` 和 `file_id` 对于无法提供它们的文件系统可为空；当它们不可靠时，仓库使用
  严格哈希而不是状态缓存。
- `indexed_at_ns` 支持竞态时间戳规则：mtime 不早于该值的文件会被重新哈希。
- `checkout_state` 记录工作树最后匹配的提交。`switch` 和 `pull` 用它（而不是分支头）
  区分本地编辑和外部提交遗留的陈旧文件；它在 `commit`、`switch` 和 `pull` 之后更新。
- `checkouts` 和 `checkout_ops` 是检出日志：每次 `switch` 或 `pull` 一行
  `checkouts` 记录目标提交和状态，每个计划中的写入或删除一行 `checkout_ops`
  记录进度，未完成的日志可以续传。
- `upstream_refs` 是 push 用于比较并交换的对象；本地 `refs` 仍是用户的分支头，可能
  领先于服务端。
- `gc` 沿引用经过提交父链和清单遍历，清理不可达的提交、清单、文件和分块，然后删除它们
  的存储对象。检出日志未完成时它拒绝运行。

## 示例查询

当前分支的状态（已修改、已新增、已删除）：

```sql
WITH target AS (
    SELECT manifest_hash FROM commits
    WHERE hash = (SELECT commit_hash FROM refs WHERE name = :branch)
)
SELECT 'modified' AS state, w.path
FROM work_index w
JOIN manifest_entries m
  ON m.manifest_hash = (SELECT manifest_hash FROM target)
 AND m.path = w.path
WHERE w.file_hash <> m.file_hash
UNION ALL
SELECT 'added', w.path
FROM work_index w
WHERE NOT EXISTS (
    SELECT 1 FROM manifest_entries m
    WHERE m.manifest_hash = (SELECT manifest_hash FROM target)
      AND m.path = w.path
)
UNION ALL
SELECT 'deleted', m.path
FROM manifest_entries m
WHERE m.manifest_hash = (SELECT manifest_hash FROM target)
  AND NOT EXISTS (SELECT 1 FROM work_index w WHERE w.path = m.path);
```

单个路径的历史：

```sql
SELECT c.hash, c.created_at_ns, c.message
FROM commits c
JOIN manifest_entries m ON m.manifest_hash = c.manifest_hash
WHERE m.path = :path
ORDER BY c.created_at_ns DESC;
```

垃圾回收的可达物理对象（草图）：

```sql
WITH RECURSIVE
reachable_commits(hash) AS (
    SELECT commit_hash FROM refs
    UNION
    SELECT commit_hash FROM upstream_refs
    UNION
    SELECT c.parent_hash
    FROM commits c
    JOIN reachable_commits r ON c.hash = r.hash
    WHERE c.parent_hash IS NOT NULL
),
reachable_manifests(hash) AS (
    SELECT DISTINCT manifest_hash
    FROM commits
    WHERE hash IN (SELECT hash FROM reachable_commits)
),
reachable_files(hash) AS (
    SELECT DISTINCT file_hash
    FROM manifest_entries
    WHERE manifest_hash IN (SELECT hash FROM reachable_manifests)
)
SELECT file_hash AS object_hash FROM files
WHERE layout = 'whole' AND file_hash IN (SELECT hash FROM reachable_files)
UNION
SELECT chunk_hash FROM file_chunks
WHERE file_hash IN (SELECT hash FROM reachable_files);
```

## 迁移策略

- schema 版本存放在 `PRAGMA user_version`。
- 迁移是有序的、只向前的 SQL 文件，在事务中应用。
- 对象格式有自己的版本（`repo.format_version` 和 `_meta/format`）；数据库与对象格式
  版本独立校验。
- 工作数据库始终可重建，因此迁移失败的客户端可以删除它并重新克隆。仓库数据库在迁移前
  需要备份。
