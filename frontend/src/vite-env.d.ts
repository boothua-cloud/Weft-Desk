/// <reference types="vite/client" />

// zmodem.js 是 2019 年的 CJS 库，没有类型声明，也没有维护中的 @types。
// 只在 src/zmodem.ts 里用到，形状在那里自己约束。
declare module 'zmodem.js' {
  const Zmodem: any
  export default Zmodem
}
