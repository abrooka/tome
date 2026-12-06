(function () {
  "use strict";

  const vscode = acquireVsCodeApi();

  const messages = window.__tomeL10n || {};

  function t(message) {
    const template = messages[message] || message;
    const values = Array.prototype.slice.call(arguments, 1);
    return template.replace(/\{(\d+)\}/g, function (match, index) {
      const value = values[Number(index)];
      return value === undefined ? match : String(value);
    });
  }

  const ROW_HEIGHT = 34;
  const LANE_WIDTH = 20;
  const LANE_PAD = 10;
  const SVG_NS = "http://www.w3.org/2000/svg";

  const view = {
    model: null,
    error: null,
    busy: false,
    filter: null,
    selected: null,
    details: new Map(),
    detailsLoading: false,
    detailsError: null,
  };

  const els = {
    repoName: document.getElementById("repo-name"),
    modeBadge: document.getElementById("mode-badge"),
    remoteLabel: document.getElementById("remote-label"),
    branchChip: document.getElementById("branch-chip"),
    upstreamChip: document.getElementById("upstream-chip"),
    warningsChip: document.getElementById("warnings-chip"),
    stamp: document.getElementById("stamp"),
    filterChip: document.getElementById("filter-chip"),
    refreshButton: document.getElementById("refresh-button"),
    pushButton: document.getElementById("push-button"),
    fetchButton: document.getElementById("fetch-button"),
    banner: document.getElementById("banner"),
    bannerText: document.getElementById("banner-text"),
    bannerAction: document.getElementById("banner-action"),
    loading: document.getElementById("loading"),
    commitCount: document.getElementById("commit-count"),
    truncation: document.getElementById("truncation"),
    commitList: document.getElementById("commit-list"),
    detailsBody: document.getElementById("details-body"),
    changesBody: document.getElementById("changes-body"),
    changesCount: document.getElementById("changes-count"),
    branchesBody: document.getElementById("branches-body"),
    remoteBody: document.getElementById("remote-body"),
  };

  function clear(node) {
    while (node.firstChild) {
      node.removeChild(node.firstChild);
    }
  }

  function el(tag, className, text) {
    const node = document.createElement(tag);
    if (className) {
      node.className = className;
    }
    if (text !== undefined) {
      node.textContent = text;
    }
    return node;
  }

  function svgEl(tag, className, attributes) {
    const node = document.createElementNS(SVG_NS, tag);
    if (className) {
      node.setAttribute("class", className);
    }
    Object.keys(attributes || {}).forEach(function (key) {
      node.setAttribute(key, String(attributes[key]));
    });
    return node;
  }

  function show(node, visible) {
    node.classList.toggle("hidden", !visible);
  }

  function laneClass(color) {
    const index = ((color % 10) + 10) % 10;
    return "lane-" + index;
  }

  function renderAll() {
    closeContextMenu();
    renderHeader();
    renderBanner();
    renderBusy();
    renderCommits();
    renderDetails();
    renderChanges();
    renderBranches();
    renderRemote();
  }

  function renderHeader() {
    const model = view.model;
    if (!model) {
      els.repoName.textContent = "Tome";
      els.modeBadge.textContent = "";
      show(els.modeBadge, false);
      els.remoteLabel.textContent = "";
      els.branchChip.textContent = "";
      clear(els.upstreamChip);
      clear(els.warningsChip);
      show(els.warningsChip, false);
      els.stamp.textContent = "";
      show(els.pushButton, false);
      show(els.fetchButton, false);
      show(els.filterChip, false);
      return;
    }

    els.repoName.textContent = model.repo.name || "tome";
    els.modeBadge.textContent = model.repo.mode || "";
    show(els.modeBadge, Boolean(model.repo.mode));
    els.remoteLabel.textContent = model.repo.remoteLabel || "";
    els.remoteLabel.title = model.repo.root;
    els.branchChip.textContent = model.branch;

    clear(els.upstreamChip);
    if (model.upstream) {
      if (model.upstream.ahead === 0 && model.upstream.behind === 0) {
        els.upstreamChip.appendChild(el("span", "upstream-ok", t("up to date")));
        els.upstreamChip.title = t("Up to date with upstream {0}", model.upstream.branch);
      } else {
        if (model.upstream.ahead > 0) {
          const ahead = el("span", "upstream-count", "\u2191" + model.upstream.ahead);
          ahead.title = t(
            "{0} commit(s) to push to {1}",
            model.upstream.ahead,
            model.upstream.branch,
          );
          els.upstreamChip.appendChild(ahead);
        }
        if (model.upstream.behind > 0) {
          const behind = el("span", "upstream-count", "\u2193" + model.upstream.behind);
          behind.title = t(
            "{0} commit(s) to pull from {1}",
            model.upstream.behind,
            model.upstream.branch,
          );
          els.upstreamChip.appendChild(behind);
        }
        els.upstreamChip.title = t("Compared with fetched upstream {0}", model.upstream.branch);
      }
    } else {
      els.upstreamChip.appendChild(el("span", "upstream-none", t("no upstream")));
      els.upstreamChip.title = t("No fetched upstream ref for this branch yet.");
    }

    show(els.warningsChip, model.warnings.length > 0);
    if (model.warnings.length > 0) {
      els.warningsChip.textContent = t("{0} warning(s)", model.warnings.length);
      els.warningsChip.title = model.warnings.join("\n");
    }

    els.stamp.textContent = t("Updated {0}", formatClock(model.generatedAt));
    els.stamp.title = formatDate(model.generatedAt);

    show(els.pushButton, model.repo.mode === "server");
    show(els.fetchButton, model.repo.mode === "server");

    if (view.filter) {
      els.filterChip.textContent = t("Branch: {0}  \u2715", view.filter);
      els.filterChip.title = t("Clear the branch filter");
      show(els.filterChip, true);
    } else {
      show(els.filterChip, false);
    }
  }

  function renderBanner() {
    if (view.error) {
      els.bannerText.textContent = view.error;
      els.banner.classList.add("error");
      els.banner.classList.remove("hidden");
      els.bannerAction.textContent = t("Retry");
      show(els.bannerAction, true);
      return;
    }
    if (view.model && view.model.warnings.length > 0) {
      els.bannerText.textContent = view.model.warnings.join(" \u00b7 ");
      els.banner.classList.remove("error");
      els.banner.classList.remove("hidden");
      show(els.bannerAction, false);
      return;
    }
    els.banner.classList.add("hidden");
  }

  function renderBusy() {
    show(els.loading, view.busy);
    show(els.stamp, !view.busy);
    els.refreshButton.disabled = view.busy;
    els.pushButton.disabled = view.busy;
    els.fetchButton.disabled = view.busy;
  }

  function visibleCommits() {
    const model = view.model;
    if (!model) {
      return [];
    }
    if (!view.filter) {
      return model.commits;
    }
    return model.commits.filter(function (commit) {
      return commit.branches.indexOf(view.filter) !== -1;
    });
  }

  function visibleLanes() {
    const model = view.model;
    if (!model) {
      return [];
    }
    if (!view.filter) {
      return model.lanes;
    }
    return model.lanes.filter(function (lane) {
      return lane.name === view.filter;
    });
  }

  function renderCommits() {
    const scrollTop = els.commitList.scrollTop;
    const scrollLeft = els.commitList.scrollLeft;
    clear(els.commitList);
    const model = view.model;
    if (!model) {
      els.commitCount.textContent = "";
      els.truncation.textContent = "";
      return;
    }

    const rows = visibleCommits();
    const lanes = visibleLanes();

    els.commitCount.textContent = view.filter
      ? t("{0} of {1} commits", rows.length, model.commits.length)
      : t("{0} commits", model.commits.length);

    if (model.truncatedBranches.length > 0) {
      els.truncation.textContent = t(
        "history limited to {0} commits per branch",
        model.logLimit,
      );
      els.truncation.title = t("Truncated: {0}", model.truncatedBranches.join(", "));
    } else {
      els.truncation.textContent = "";
      els.truncation.title = "";
    }

    if (rows.length === 0) {
      const empty = el("div", "empty");
      empty.appendChild(
        el(
          "p",
          "empty-title",
          model.commits.length === 0 ? t("No commits yet") : t("No commits for this branch"),
        ),
      );
      empty.appendChild(
        el(
          "p",
          "muted",
          model.commits.length === 0
            ? t("Run tome commit to record the first snapshot.")
            : t("Clear the branch filter to see the full history."),
        ),
      );
      els.commitList.appendChild(empty);
      return;
    }

    const globalIndex = new Map();
    model.commits.forEach(function (commit, index) {
      globalIndex.set(commit.hash, index);
    });

    const graphWidth = lanes.length > 0 ? lanes.length * LANE_WIDTH + LANE_PAD * 2 : 0;
    els.commitList.style.setProperty("--graph-width", graphWidth + "px");

    if (lanes.length > 0) {
      els.commitList.appendChild(buildGraph(rows, lanes, globalIndex, graphWidth));
    }

    const localColors = new Map();
    model.localBranches.forEach(function (branch) {
      localColors.set(branch.name, branch.color);
    });

    rows.forEach(function (commit) {
      els.commitList.appendChild(buildCommitRow(commit, localColors));
    });

    els.commitList.scrollTop = scrollTop;
    els.commitList.scrollLeft = scrollLeft;
  }

  function buildGraph(rows, lanes, globalIndex, graphWidth) {
    const svg = svgEl("svg", "lanes", {
      width: graphWidth,
      height: rows.length * ROW_HEIGHT,
    });

    const laneVisible = lanes.map(function (lane, lanePosition) {
      const x = LANE_PAD + lanePosition * LANE_WIDTH + LANE_WIDTH / 2;
      const positions = [];
      rows.forEach(function (commit, rowIndex) {
        const global = globalIndex.get(commit.hash);
        if (global !== undefined && lane.rows.indexOf(global) !== -1) {
          positions.push(rowIndex);
        }
      });
      return { lane: lane, x: x, positions: positions };
    });

    laneVisible.forEach(function (entry) {
      if (entry.positions.length === 0) {
        return;
      }
      const first = entry.positions[0] * ROW_HEIGHT + ROW_HEIGHT / 2;
      const last = entry.positions[entry.positions.length - 1] * ROW_HEIGHT + ROW_HEIGHT / 2;
      svg.appendChild(
        svgEl("line", "lane-line " + laneClass(entry.lane.color), {
          x1: entry.x,
          x2: entry.x,
          y1: first,
          y2: last,
        }),
      );
    });

    rows.forEach(function (commit, rowIndex) {
      const hits = laneVisible.filter(function (entry) {
        return entry.positions.indexOf(rowIndex) !== -1;
      });
      if (hits.length < 2) {
        return;
      }
      const y = rowIndex * ROW_HEIGHT + ROW_HEIGHT / 2;
      for (let i = 0; i < hits.length - 1; i += 1) {
        svg.appendChild(
          svgEl("line", "lane-link " + laneClass(hits[i].lane.color), {
            x1: hits[i].x,
            x2: hits[i + 1].x,
            y1: y,
            y2: y,
          }),
        );
      }
    });

    laneVisible.forEach(function (entry) {
      entry.positions.forEach(function (rowIndex, positionInLane) {
        const y = rowIndex * ROW_HEIGHT + ROW_HEIGHT / 2;
        svg.appendChild(
          svgEl("circle", "lane-dot " + laneClass(entry.lane.color), {
            cx: entry.x,
            cy: y,
            r: 4.5,
          }),
        );
        if (positionInLane === 0) {
          svg.appendChild(
            svgEl("circle", "lane-ring " + laneClass(entry.lane.color), {
              cx: entry.x,
              cy: y,
              r: 7.5,
            }),
          );
        }
      });
    });

    return svg;
  }

  function buildRefs(commit, localColors) {
    const refs = el("span", "refs");
    commit.refs.forEach(function (ref) {
      if (ref.kind === "local") {
        const color = localColors.has(ref.name) ? localColors.get(ref.name) : 0;
        const badge = el("span", "ref local " + laneClass(color), ref.name);
        if (ref.current) {
          badge.classList.add("current");
          badge.title = t("Current branch");
        } else {
          badge.title = t("Local branch {0}", ref.name);
        }
        refs.appendChild(badge);
      } else {
        const badge = el("span", "ref remote", t("remote: {0}", ref.name));
        badge.title = t("Remote branch {0}", ref.name);
        refs.appendChild(badge);
      }
    });
    if (commit.unpushed) {
      const badge = el("span", "ref unpushed", t("unpushed"));
      badge.title = t("This commit is not on the fetched upstream yet");
      refs.appendChild(badge);
    }
    if (commit.ghost) {
      refs.appendChild(el("span", "ref ghost", t("not fetched")));
    }
    return refs;
  }

  function buildCommitRow(commit, localColors) {
    const row = el("div", "commit-row" + (commit.ghost ? " ghost" : ""));
    row.tabIndex = 0;
    row.setAttribute("role", "button");
    row.dataset.hash = commit.hash;
    if (view.selected === commit.hash) {
      row.classList.add("selected");
    }

    const body = el("div", "commit-body");
    const line = el("div", "commit-line");
    line.appendChild(buildRefs(commit, localColors));
    const subject = el("span", "subject", commit.subject);
    subject.title = commit.message;
    line.appendChild(subject);

    const meta = el("div", "commit-meta");
    meta.appendChild(el("span", "hash", commit.shortHash));
    meta.appendChild(el("span", "dot-sep", "\u00b7"));
    if (commit.ghost) {
      meta.appendChild(el("span", "time", t("not in local history")));
    } else {
      meta.appendChild(el("span", "author", commit.authorName || t("unknown author")));
      meta.appendChild(el("span", "dot-sep", "\u00b7"));
      meta.appendChild(el("span", "time", timeAgo(commit.date)));
    }
    meta.title = commit.hash + (commit.date ? "\n" + formatDate(commit.date) : "");

    body.appendChild(line);
    body.appendChild(meta);
    row.appendChild(body);

    row.addEventListener("click", function () {
      selectCommit(commit);
    });
    row.addEventListener("keydown", function (event) {
      if (event.key === "Enter" || event.key === " ") {
        event.preventDefault();
        selectCommit(commit);
      }
    });
    row.addEventListener("contextmenu", function (event) {
      event.preventDefault();
      event.stopPropagation();
      openContextMenu(
        event.clientX,
        event.clientY,
        commit.ghost ? t("{0} (not fetched)", commit.shortHash) : commit.shortHash,
        commitMenuItems(commit),
      );
    });
    return row;
  }

  function commitMenuItems(commit) {
    const items = [];
    if (!commit.ghost) {
      items.push({
        label: t("Create Branch Here…"),
        run: function () {
          postAction({ type: "createBranch", hash: commit.hash });
        },
      });
    }
    commit.refs.forEach(function (ref) {
      if (ref.kind !== "local" || ref.current) {
        return;
      }
      items.push({
        label: t("Switch to {0}", ref.name),
        run: function () {
          postAction({ type: "switchBranch", name: ref.name });
        },
      });
    });
    const serverMode = Boolean(view.model && view.model.repo.mode === "server");
    if (serverMode) {
      items.push({ separator: true });
      items.push({
        label: t("Push Current Branch"),
        run: function () {
          vscode.postMessage({ type: "push" });
        },
      });
      items.push({
        label: t("Pull Current Branch"),
        run: function () {
          vscode.postMessage({ type: "pull" });
        },
      });
      items.push({
        label: t("Fetch Remote"),
        run: function () {
          vscode.postMessage({ type: "fetch" });
        },
      });
    }
    if (!commit.ghost) {
      items.push({ separator: true });
      items.push({
        label: t("Restore Files from This Commit…"),
        run: function () {
          postAction({ type: "restoreFile", hash: commit.hash });
        },
      });
      items.push({
        label: t("Copy Commit Message"),
        run: function () {
          postAction({ type: "copyMessage", message: commit.message });
        },
      });
    }
    items.push({
      label: t("Copy Commit Hash"),
      run: function () {
        postAction({ type: "copyHash", hash: commit.hash });
      },
    });
    return items;
  }

  function selectCommit(commit) {
    view.selected = commit.hash;
    view.detailsError = null;
    if (commit.ghost || view.details.has(commit.hash)) {
      view.detailsLoading = false;
      renderCommits();
      renderDetails();
      return;
    }
    view.detailsLoading = true;
    renderCommits();
    renderDetails();
    vscode.postMessage({ type: "selectCommit", hash: commit.hash, parent: commit.parent || "" });
  }

  function renderDetails() {
    clear(els.detailsBody);
    const model = view.model;
    if (!model) {
      return;
    }
    if (!view.selected) {
      els.detailsBody.appendChild(el("p", "muted", t("Select a commit to see its details.")));
      return;
    }
    const commit = model.commits.find(function (item) {
      return item.hash === view.selected;
    });
    if (!commit) {
      view.selected = null;
      els.detailsBody.appendChild(el("p", "muted", t("Select a commit to see its details.")));
      return;
    }

    const localColors = new Map();
    model.localBranches.forEach(function (branch) {
      localColors.set(branch.name, branch.color);
    });

    const head = el("div", "detail-head");
    head.appendChild(el("div", "detail-subject", commit.subject));
    head.appendChild(buildRefs(commit, localColors));
    els.detailsBody.appendChild(head);

    const grid = el("div", "detail-grid");
    addDetailRow(grid, t("Commit"), commit.hash, true);
    addDetailRow(grid, t("Author"), authorText(commit), false);
    addDetailRow(grid, t("Date"), commit.date ? formatDate(commit.date) : t("unknown"), false);
    if (commit.parent) {
      addDetailRow(grid, t("Parent"), commit.parent, true);
    }
    if (commit.unpushed) {
      addDetailRow(grid, t("Status"), t("not pushed upstream"), false);
    }
    els.detailsBody.appendChild(grid);

    if (commit.ghost) {
      els.detailsBody.appendChild(
        el(
          "p",
          "muted",
          t("This remote head is not in the local history yet. Fetch or pull the branch to download it."),
        ),
      );
      return;
    }

    if (commit.message.trim() !== "" && commit.message.trim() !== commit.subject) {
      els.detailsBody.appendChild(el("pre", "detail-message", commit.message));
    }

    const sectionTitle = el("div", "detail-section-title");
    const details = view.details.get(commit.hash);
    if (view.detailsLoading) {
      sectionTitle.textContent = t("Changes");
      els.detailsBody.appendChild(sectionTitle);
      els.detailsBody.appendChild(el("p", "muted", t("Loading changed files…")));
      return;
    }
    if (view.detailsError) {
      sectionTitle.textContent = t("Changes");
      els.detailsBody.appendChild(sectionTitle);
      els.detailsBody.appendChild(el("p", "muted", view.detailsError));
      return;
    }
    if (!details) {
      return;
    }

    sectionTitle.textContent =
      details.source === "diff"
        ? t("Changes vs parent ({0})", details.total)
        : t("Snapshot files ({0})", details.total);
    els.detailsBody.appendChild(sectionTitle);

    if (details.files.length === 0) {
      els.detailsBody.appendChild(
        el("p", "muted", t("No file changes are recorded for this commit.")),
      );
      return;
    }

    const list = el("div", "file-list");
    details.files.forEach(function (file) {
      list.appendChild(buildFileRow(file));
    });
    els.detailsBody.appendChild(list);

    if (details.truncated) {
      els.detailsBody.appendChild(
        el(
          "p",
          "muted",
          t("Showing the first {0} of {1} files.", details.files.length, details.total),
        ),
      );
    }
  }

  function addDetailRow(grid, label, value, mono) {
    const row = el("div", "detail-row");
    row.appendChild(el("span", "detail-label", label));
    const node = el("span", "detail-value" + (mono ? " mono selectable" : ""), value);
    node.title = value;
    row.appendChild(node);
    grid.appendChild(row);
  }

  function authorText(commit) {
    if (!commit.authorName) {
      return t("unknown");
    }
    if (commit.authorEmail) {
      return commit.authorName + " <" + commit.authorEmail + ">";
    }
    return commit.authorName;
  }

  function buildFileRow(file) {
    const row = el("div", "file-row");
    row.title = file.path;
    row.appendChild(el("span", "kind " + file.kind, kindLetter(file.kind)));
    row.appendChild(el("span", "file-path", file.path));
    const size = sizeText(file);
    if (size !== "") {
      row.appendChild(el("span", "file-size", size));
    }
    row.addEventListener("click", function () {
      vscode.postMessage({ type: "openFile", path: file.path });
    });
    return row;
  }

  function renderChanges() {
    clear(els.changesBody);
    const model = view.model;
    if (!model) {
      show(els.changesCount, false);
      return;
    }
    show(els.changesCount, model.changes.length > 0);
    els.changesCount.textContent = String(model.changes.length);

    if (model.changes.length === 0) {
      els.changesBody.appendChild(el("p", "muted", t("Working tree clean.")));
      return;
    }

    const changes = model.changes.slice().sort(function (left, right) {
      return left.path.localeCompare(right.path);
    });
    const list = el("div", "file-list");
    changes.forEach(function (change) {
      const row = el("div", "file-row");
      row.title = change.path;
      row.appendChild(el("span", "kind " + change.kind, kindLetter(change.kind)));
      row.appendChild(el("span", "file-path", change.path));
      row.addEventListener("click", function () {
        vscode.postMessage({ type: "openFile", path: change.path });
      });
      list.appendChild(row);
    });
    els.changesBody.appendChild(list);
  }

  function renderBranches() {
    clear(els.branchesBody);
    const model = view.model;
    if (!model) {
      return;
    }
    if (model.localBranches.length === 0) {
      els.branchesBody.appendChild(
        el("p", "muted", t("No branches yet. The first commit creates one.")),
      );
      return;
    }

    const list = el("div", "branch-list");
    model.localBranches.forEach(function (branch) {
      const row = el("div", "branch-row");
      if (branch.current) {
        row.classList.add("current");
      }
      if (view.filter === branch.name) {
        row.classList.add("active");
      }
      row.title =
        branch.commit +
        (branch.updatedAt ? "\n" + t("updated {0}", formatDate(branch.updatedAt)) : "");
      row.appendChild(el("span", "lane-swatch " + laneClass(branch.color)));
      const name = el("span", "branch-name", branch.name);
      if (branch.current) {
        name.appendChild(el("span", "current-mark", t(" (current)")));
      }
      row.appendChild(name);
      const hint = relationLabel(branch);
      if (hint !== "") {
        row.appendChild(el("span", "branch-hint", hint));
      }
      row.addEventListener("click", function () {
        view.filter = view.filter === branch.name ? null : branch.name;
        renderAll();
      });
      row.addEventListener("contextmenu", function (event) {
        event.preventDefault();
        event.stopPropagation();
        openContextMenu(event.clientX, event.clientY, branch.name, branchMenuItems(branch));
      });
      list.appendChild(row);
    });
    els.branchesBody.appendChild(list);
  }

  function branchMenuItems(branch) {
    const items = [];
    const serverMode = Boolean(view.model && view.model.repo.mode === "server");
    if (branch.current && serverMode) {
      items.push({
        label: t("Push Branch"),
        run: function () {
          vscode.postMessage({ type: "push" });
        },
      });
      items.push({
        label: t("Pull Branch"),
        run: function () {
          vscode.postMessage({ type: "pull" });
        },
      });
      items.push({ separator: true });
    }
    if (!branch.current) {
      items.push({
        label: t("Switch to {0}", branch.name),
        run: function () {
          postAction({ type: "switchBranch", name: branch.name });
        },
      });
    }
    items.push({
      label: t("Rename Branch…"),
      run: function () {
        postAction({ type: "renameBranch", name: branch.name });
      },
    });
    if (!branch.current) {
      items.push({
        label: t("Delete Branch…"),
        run: function () {
          postAction({ type: "deleteBranch", name: branch.name });
        },
        danger: true,
      });
    }
    items.push({
      label: t("Copy Branch Head"),
      run: function () {
        postAction({ type: "copyHash", hash: branch.commit });
      },
    });
    return items;
  }

  function renderRemote() {
    clear(els.remoteBody);
    const model = view.model;
    if (!model) {
      return;
    }

    if (model.repo.mode === "server") {
      const endpoint = el(
        "div",
        "remote-endpoint mono",
        model.repo.remoteLabel || t("not configured"),
      );
      endpoint.title = model.repo.remoteLabel || "";
      els.remoteBody.appendChild(endpoint);

      if (!model.remoteAvailable) {
        els.remoteBody.appendChild(
          el("p", "muted", t("Remote branches were not loaded. Refresh or fetch to try again.")),
        );
        return;
      }
      if (model.remoteBranches.length === 0) {
        els.remoteBody.appendChild(el("p", "muted", t("The server lists no branches.")));
        return;
      }

      const list = el("div", "branch-list");
      model.remoteBranches.forEach(function (branch) {
        const row = el("div", "branch-row");
        row.title = branch.commit;
        row.appendChild(el("span", "lane-swatch remote-swatch"));
        row.appendChild(el("span", "branch-name", branch.name));
        row.appendChild(el("span", "branch-hint", remoteRelationLabel(branch)));
        list.appendChild(row);
      });
      els.remoteBody.appendChild(list);
      return;
    }

    const folder = el(
      "div",
      "remote-endpoint mono",
      model.repo.remotePath || t("not configured"),
    );
    folder.title = model.repo.remotePath || "";
    els.remoteBody.appendChild(folder);
    els.remoteBody.appendChild(
      el(
        "p",
        "muted",
        t("Local mode keeps authoritative metadata in the remote folder, so the branch state above is the remote state."),
      ),
    );
  }

  function relationLabel(branch) {
    switch (branch.relation) {
      case "synced":
        return t("synced");
      case "ahead":
        return branch.ahead !== undefined
          ? t("↑{0} to push", branch.ahead)
          : t("local ahead");
      case "behind":
        return branch.behind !== undefined
          ? t("↓{0} to pull", branch.behind)
          : t("remote ahead");
      case "diverged":
        return t("↑{0} ↓{1}", branch.ahead, branch.behind);
      default:
        return "";
    }
  }

  function remoteRelationLabel(branch) {
    if (!branch.localPresent) {
      return t("no local branch");
    }
    switch (branch.relation) {
      case "synced":
        return t("synced");
      case "ahead":
        return branch.ahead !== undefined ? t("local ↑{0}", branch.ahead) : t("local ahead");
      case "behind":
        return t("not fetched");
      default:
        return "";
    }
  }

  function kindLetter(kind) {
    switch (kind) {
      case "added":
        return "A";
      case "modified":
        return "M";
      case "deleted":
        return "D";
      default:
        return "?";
    }
  }

  function sizeText(file) {
    switch (file.kind) {
      case "added":
        return file.newSize !== undefined ? "+" + formatBytes(file.newSize) : "";
      case "modified":
        if (file.oldSize !== undefined && file.newSize !== undefined) {
          return formatBytes(file.oldSize) + " \u2192 " + formatBytes(file.newSize);
        }
        return "";
      case "deleted":
        return file.oldSize !== undefined ? "\u2212" + formatBytes(file.oldSize) : "";
      default:
        return "";
    }
  }

  function formatBytes(bytes) {
    const units = ["B", "KiB", "MiB", "GiB", "TiB"];
    let value = bytes;
    let unit = 0;
    while (value >= 1024 && unit < units.length - 1) {
      value /= 1024;
      unit += 1;
    }
    if (unit === 0) {
      return String(bytes) + " B";
    }
    return value.toFixed(value >= 10 ? 0 : 1) + " " + units[unit];
  }

  function timeAgo(iso) {
    const time = Date.parse(iso);
    if (Number.isNaN(time)) {
      return "";
    }
    const diff = Date.now() - time;
    const minute = 60 * 1000;
    const hour = 60 * minute;
    const day = 24 * hour;
    if (diff < minute) {
      return t("just now");
    }
    if (diff < hour) {
      return t("{0} min ago", Math.floor(diff / minute));
    }
    if (diff < day) {
      return t("{0} h ago", Math.floor(diff / hour));
    }
    if (diff < 30 * day) {
      return t("{0} d ago", Math.floor(diff / day));
    }
    return new Date(time).toLocaleDateString();
  }

  function formatDate(iso) {
    const time = Date.parse(iso);
    if (Number.isNaN(time)) {
      return iso;
    }
    return new Date(time).toLocaleString();
  }

  function formatClock(iso) {
    const time = Date.parse(iso);
    if (Number.isNaN(time)) {
      return "";
    }
    return new Date(time).toLocaleTimeString();
  }

  let openMenu = null;

  function postAction(action) {
    vscode.postMessage({ type: "action", action: action });
  }

  function closeContextMenu() {
    if (openMenu) {
      openMenu.remove();
      openMenu = null;
    }
  }

  function openContextMenu(x, y, header, items) {
    closeContextMenu();
    const menu = el("div", "context-menu");
    menu.setAttribute("role", "menu");
    if (header) {
      menu.appendChild(el("div", "context-header", header));
    }
    items.forEach(function (item) {
      if (item.separator) {
        menu.appendChild(el("div", "context-separator"));
        return;
      }
      const node = el("button", "context-item" + (item.danger ? " danger" : ""), item.label);
      node.type = "button";
      node.setAttribute("role", "menuitem");
      node.addEventListener("click", function (event) {
        event.stopPropagation();
        closeContextMenu();
        item.run();
      });
      menu.appendChild(node);
    });
    document.body.appendChild(menu);
    const rect = menu.getBoundingClientRect();
    const left = Math.max(4, Math.min(x, window.innerWidth - rect.width - 8));
    const top = Math.max(4, Math.min(y, window.innerHeight - rect.height - 8));
    menu.style.left = left + "px";
    menu.style.top = top + "px";
    openMenu = menu;
  }

  window.addEventListener("message", function (event) {
    const message = event.data;
    switch (message.type) {
      case "state": {
        const model = message.state;
        view.model = model;
        view.error = null;
        view.details = new Map();
        view.detailsError = null;
        if (view.filter && !model.localBranches.some(function (branch) {
          return branch.name === view.filter;
        })) {
          view.filter = null;
        }
        const selected = model.commits.find(function (commit) {
          return commit.hash === view.selected;
        });
        view.selected = selected ? selected.hash : null;
        view.detailsLoading = Boolean(selected && !selected.ghost);
        renderAll();
        if (selected && !selected.ghost) {
          vscode.postMessage({
            type: "selectCommit",
            hash: selected.hash,
            parent: selected.parent || "",
          });
        }
        break;
      }
      case "busy":
        view.busy = Boolean(message.busy);
        renderBusy();
        break;
      case "error":
        view.model = null;
        view.error = String(message.message || t("Unknown error"));
        view.selected = null;
        view.detailsLoading = false;
        view.detailsError = null;
        renderAll();
        break;
      case "details":
        view.details.set(message.details.hash, message.details);
        if (view.selected === message.details.hash) {
          view.detailsLoading = false;
          view.detailsError = null;
          renderDetails();
        }
        break;
      case "detailsLoading":
        if (view.selected === message.hash) {
          view.detailsLoading = true;
          view.detailsError = null;
          renderDetails();
        }
        break;
      case "detailsError":
        if (view.selected === message.hash) {
          view.detailsLoading = false;
          view.detailsError = String(message.message || t("Could not load this commit."));
          renderDetails();
        }
        break;
      default:
        break;
    }
  });

  els.refreshButton.addEventListener("click", function () {
    vscode.postMessage({ type: "refresh" });
  });
  els.pushButton.addEventListener("click", function () {
    vscode.postMessage({ type: "push" });
  });
  els.fetchButton.addEventListener("click", function () {
    vscode.postMessage({ type: "fetch" });
  });
  els.bannerAction.addEventListener("click", function () {
    vscode.postMessage({ type: "refresh" });
  });
  els.filterChip.addEventListener("click", function () {
    view.filter = null;
    renderAll();
  });

  document.addEventListener("click", closeContextMenu);
  document.addEventListener("contextmenu", function () {
    closeContextMenu();
  });
  document.addEventListener("scroll", closeContextMenu, true);
  window.addEventListener("blur", closeContextMenu);
  document.addEventListener("keydown", function (event) {
    if (event.key === "Escape") {
      closeContextMenu();
    }
  });

  renderAll();
  vscode.postMessage({ type: "ready" });
})();
