---
layout: home

hero:
  name: TOME
  text: 为大型二进制资产做版本管理
  tagline: 像 Git 一样的分支与历史，面向设计文件、视频、压缩包和游戏资源。内容按 SHA-256 只存一份，永不覆写。
  image:
    src: /logo-padded-light.svg
    alt: TOME
  actions:
    - theme: brand
      text: 开始使用
      link: /zh/guide/introduction
    - theme: alt
      text: 快速开始
      link: /zh/guide/quickstart
    - theme: alt
      text: GitHub
      link: https://github.com/abrooka/tome

features:
  - title: 内容寻址存储
    details: 每个文件和分块都以 SHA-256 作为标识。相同字节在每个仓库中只存一份。
  - title: 整文件快照
    details: 每次提交记录全部被跟踪路径的清单。切换分支只是查表，而不是重放差异。
  - title: 分块传输
    details: 大文件被拆成固定或内容定义的分块，可并发上传，并能按分块续传。
  - title: 本地或服务端模式
    details: 远端可以是一个文件夹，也可以运行内置服务端，后端使用文件夹或 S3 兼容存储。
  - title: 默认安全
    details: 检出带日志且可续传，任何写入前都会先报告本地改动，每次读取都校验哈希。
  - title: 便于脚本调用
    details: 所有检查类命令都支持 JSON 输出，大多数写入类命令提供 dry-run 预览。
---

## 为什么需要 TOME？

Git 是为文本设计的。它用差异存储历史，逐行比较文件，并定期打包重写。面对 2 GB 的设计文件或视频工程，这些设计代价高昂且往往没有意义：二进制格式无法合并，一次很小的修改也会生成一份新的完整数据。

TOME 面向二进制资产换了一条路径：

- **提交就是完整快照**——记录每条被跟踪路径的清单。
- 内容按 **SHA-256 寻址**，只存一份，永不覆写。
- 大文件**切成分块**，传输可并发、可续传。
- 历史是**线性**的，没有需要解决的合并提交。

从[简介](/zh/guide/introduction)读起，或直接跳到[快速开始](/zh/guide/quickstart)。
