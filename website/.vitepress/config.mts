import { defineConfig } from 'vitepress'

const github = 'https://github.com/abrooka/tome'
const base = process.env.DOCS_BASE ?? '/'

const enSidebar = [
  {
    text: 'Getting Started',
    items: [
      { text: 'Introduction', link: '/guide/introduction' },
      { text: 'Installation', link: '/guide/installation' },
      { text: 'Quick start', link: '/guide/quickstart' }
    ]
  },
  {
    text: 'Using TOME',
    items: [
      { text: 'Core concepts', link: '/guide/concepts' },
      { text: 'Everyday workflow', link: '/guide/workflow' },
      { text: 'Branches and switching', link: '/guide/branches' },
      { text: 'Viewing and restoring files', link: '/guide/viewing' },
      { text: 'Server mode', link: '/guide/collaboration' },
      { text: 'Integrity and maintenance', link: '/guide/maintenance' },
      { text: 'Configuration', link: '/guide/configuration' },
      { text: 'FAQ', link: '/guide/faq' }
    ]
  },
  {
    text: 'Reference',
    items: [{ text: 'CLI reference', link: '/reference/cli' }]
  },
  {
    text: 'Developer Tools',
    items: [{ text: 'VS Code extension', link: '/tools/vscode-extension' }]
  },
  {
    text: 'Advanced',
    items: [{ text: 'How TOME works', link: '/advanced/architecture' }]
  }
]

const zhSidebar = [
  {
    text: '开始使用',
    items: [
      { text: '简介', link: '/zh/guide/introduction' },
      { text: '安装', link: '/zh/guide/installation' },
      { text: '快速开始', link: '/zh/guide/quickstart' }
    ]
  },
  {
    text: '使用指南',
    items: [
      { text: '核心概念', link: '/zh/guide/concepts' },
      { text: '日常操作', link: '/zh/guide/workflow' },
      { text: '分支与切换', link: '/zh/guide/branches' },
      { text: '查看与还原文件', link: '/zh/guide/viewing' },
      { text: '服务端模式', link: '/zh/guide/collaboration' },
      { text: '完整性与维护', link: '/zh/guide/maintenance' },
      { text: '配置', link: '/zh/guide/configuration' },
      { text: '常见问题', link: '/zh/guide/faq' }
    ]
  },
  {
    text: '参考',
    items: [{ text: '命令行参考', link: '/zh/reference/cli' }]
  },
  {
    text: '开发工具集成',
    items: [{ text: 'VS Code 扩展', link: '/zh/tools/vscode-extension' }]
  },
  {
    text: '进阶',
    items: [{ text: 'TOME 的工作原理', link: '/zh/advanced/architecture' }]
  }
]

export default defineConfig({
  base,
  title: 'TOME',
  description: 'Version large binary assets with Git-like branches and history.',
  lastUpdated: true,
  head: [['link', { rel: 'icon', type: 'image/svg+xml', href: `${base}logo-tight-light.svg` }]],
  themeConfig: {
    logo: {
      light: '/logo-tight-light.svg',
      dark: '/logo-tight-dark.svg',
      alt: 'TOME'
    },
    socialLinks: [{ icon: 'github', link: github }],
    search: {
      provider: 'local'
    },
    editLink: {
      pattern: `${github}/edit/main/website/:path`,
      text: 'Edit this page on GitHub'
    },
    footer: {
      message: 'Released under the BSD 3-Clause License.',
      copyright: 'Copyright © 2026 Abrooka'
    }
  },
  locales: {
    root: {
      label: 'English',
      lang: 'en-US',
      themeConfig: {
        nav: [
          { text: 'Guide', link: '/guide/introduction', activeMatch: '/guide/' },
          { text: 'Reference', link: '/reference/cli', activeMatch: '/reference/' },
          { text: 'Tools', link: '/tools/vscode-extension', activeMatch: '/tools/' },
          { text: 'Advanced', link: '/advanced/architecture', activeMatch: '/advanced/' }
        ],
        sidebar: enSidebar
      }
    },
    zh: {
      label: '简体中文',
      lang: 'zh-CN',
      link: '/zh/',
      title: 'TOME 文档',
      description: '用类似 Git 的分支与历史管理大型二进制资产。',
      themeConfig: {
        nav: [
          { text: '指南', link: '/zh/guide/introduction', activeMatch: '/zh/guide/' },
          { text: '参考', link: '/zh/reference/cli', activeMatch: '/zh/reference/' },
          { text: '工具', link: '/zh/tools/vscode-extension', activeMatch: '/zh/tools/' },
          { text: '进阶', link: '/zh/advanced/architecture', activeMatch: '/zh/advanced/' }
        ],
        sidebar: zhSidebar,
        editLink: {
          pattern: `${github}/edit/main/website/:path`,
          text: '在 GitHub 上编辑此页'
        },
        footer: {
          message: '基于 BSD 3-Clause 许可证发布。',
          copyright: 'Copyright © 2026 Abrooka'
        }
      }
    }
  }
})
