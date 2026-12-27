import type { Capabilities } from './api'

// 按服务端版本决定展示哪些功能。后端在 capabilities.apiV0 / policyGrants
// 里给了结论，这里再按版本串兜底：探测还没回来或拿到的是旧缓存时，
// 不会把新功能先亮给旧版服务端。
export interface ServerFeatures {
  /** headscale 0.30+：设备批准、远程更新客户端、节点健康检查、服务端信息 */
  v030: boolean
  /** headscale 0.26+：策略里的 grants 与 nodeAttrs */
  grants: boolean
}

function majorMinor(v: string): [number, number] | null {
  const m = /^v?(\d+)\.(\d+)/i.exec((v || '').trim())
  return m ? [parseInt(m[1], 10), parseInt(m[2], 10)] : null
}

export function serverFeatures(cap?: Partial<Capabilities> | null): ServerFeatures {
  const ver = majorMinor(cap?.version || '')
  const v030 =
    cap?.apiStyle === 'v0 API' ||
    cap?.apiV0 === true ||
    (!!ver && (ver[0] > 0 || ver[1] >= 30))
  const grants =
    v030 ||
    cap?.policyGrants === true ||
    (!!ver && (ver[0] > 0 || ver[1] >= 26))
  return { v030, grants }
}
