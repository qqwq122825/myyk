/** Honest, presentation-only inventory. No item has a command or request handler. */
export const UNAVAILABLE_ACTION_TITLE = '该能力尚未接入，点击不会发送请求'

export const DEVICE_ACTION_GROUPS = [
  {
    id: 'picture-support',
    label: '画面支持',
    actions: [
      { id: 'reader', label: '阅读器' },
      { id: 'hd-snapshot', label: 'HD 截图' },
      { id: 'camera', label: '摄像头' },
    ],
  },
  {
    id: 'black-screen',
    label: '黑屏控制',
    actions: [
      { id: 'black-screen-plain', label: '纯黑屏' },
      { id: 'black-screen-system', label: '系统黑屏' },
      { id: 'black-screen-update', label: '更新黑屏' },
      { id: 'black-screen-close', label: '关闭黑屏' },
    ],
  },
  {
    id: 'uninstall-protection',
    label: '应用卸载保护',
    actions: [
      { id: 'uninstall-protection-state', label: '当前：关闭' },
      { id: 'uninstall', label: '一键卸载' },
    ],
  },
  {
    id: 'maintenance',
    label: '状态与维护',
    actions: [
      { id: 'do-not-disturb', label: '勿扰' },
      { id: 'cancel-do-not-disturb', label: '取消勿扰' },
      { id: 'restart-app', label: '重启应用' },
    ],
  },
  {
    id: 'security',
    label: '安全工具',
    actions: [
      { id: 'lock-screen-password', label: '捕获锁屏密码' },
      { id: 'template', label: '模版' },
    ],
  },
] as const

export const UNAVAILABLE_ACTION_LABELS = Object.freeze(
  DEVICE_ACTION_GROUPS.flatMap(group => group.actions.map(action => action.label)),
)

export const UNAVAILABLE_ACTION_COUNT = UNAVAILABLE_ACTION_LABELS.length
