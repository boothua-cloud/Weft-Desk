# 前端

Vue 3 + TypeScript + Vite，由 Wails 嵌入到桌面应用中。

```bash
npm install
npm run build      # 类型检查并构建到 dist/
npm run build:dev  # 开发模式构建，不压缩
npm run dev        # 单独启动 Vite 开发服务器
```

页面在 `src/views/`，组件在 `src/components/`，中文文案直接写在模板的 `t('...')` 中，英文翻译在 `src/i18n.en.ts`。

Wails 生成的绑定位于 `bindings/`，不要手动编辑。
