import { useEffect, useId, useRef } from 'react'
import { DEVICE_ACTION_GROUPS, UNAVAILABLE_ACTION_TITLE } from './device-actions'

export interface DeviceActionSidebarProps {
  compact: boolean
  open: boolean
  onClose(): void
  onActionsTarget(node: HTMLDivElement | null): void
}

const FOCUSABLE = 'button:not([disabled]), a[href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'

export function DeviceActionSidebar({ compact, open, onClose, onActionsTarget }: DeviceActionSidebarProps) {
  const titleId = useId()
  const sidebar = useRef<HTMLElement>(null)
  const closeButton = useRef<HTMLButtonElement>(null)
  const closeAction = useRef(onClose)
  closeAction.current = onClose

  useEffect(() => {
    if (!compact || !open) return
    const previous = document.activeElement
    closeButton.current?.focus()

    function onKeyDown(event: KeyboardEvent) {
      if (event.key === 'Escape') {
        event.preventDefault()
        event.stopPropagation()
        closeAction.current()
      } else if (event.key === 'Tab') {
        const panel = sidebar.current
        if (!panel) return
        const controls = [...panel.querySelectorAll<HTMLElement>(FOCUSABLE)]
          .filter(node => !node.closest('[hidden]'))
        const first = controls[0]
        const last = controls[controls.length - 1]
        if (!first || !last) {
          event.preventDefault()
          panel.focus()
        } else if (!panel.contains(document.activeElement)) {
          event.preventDefault()
          first.focus()
        } else if (event.shiftKey && document.activeElement === first) {
          event.preventDefault()
          last.focus()
        } else if (!event.shiftKey && document.activeElement === last) {
          event.preventDefault()
          first.focus()
        }
      }
    }

    document.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('keydown', onKeyDown)
      if (previous instanceof HTMLElement && previous.isConnected) previous.focus()
    }
  }, [compact, open])

  return (
    <div
      className={`device-actions-shell${compact ? ' is-compact' : ''}${compact && open ? ' is-open' : ''}`}
      hidden={compact && !open}
    >
      {compact && (
        <button
          type="button"
          className="device-actions-backdrop"
          aria-label="关闭操作面板"
          tabIndex={-1}
          onClick={onClose}
        />
      )}
      <aside
        id="device-action-sidebar"
        className="device-actions-sidebar"
        ref={sidebar}
        role={compact ? 'dialog' : undefined}
        aria-modal={compact && open ? true : undefined}
        aria-labelledby={titleId}
        tabIndex={-1}
      >
        <div className="device-actions-header">
          <h2 id={titleId}>设备操作</h2>
          {compact && (
            <button
              ref={closeButton}
              type="button"
              className="device-actions-close"
              onClick={onClose}
              aria-label="关闭操作面板"
            >
              关闭
            </button>
          )}
        </div>
        {DEVICE_ACTION_GROUPS.map(group => (
          <section className="device-actions-group" key={group.id} aria-labelledby={`${titleId}-${group.id}`}>
            <div className="device-actions-group-heading">
              <h3 id={`${titleId}-${group.id}`}>{group.label}</h3>
              <span className="device-actions-count">待接入 {group.actions.length}</span>
            </div>
            {group.id === 'picture-support' && (
              <div className="device-actions-available-target" ref={onActionsTarget} />
            )}
            <div className="device-actions-list">
              {group.actions.map(action => (
                <button
                  type="button"
                  className="device-actions-button"
                  key={action.id}
                  disabled
                  data-unavailable-action={action.id}
                  title={UNAVAILABLE_ACTION_TITLE}
                  aria-label={action.label}
                >
                  <span>{action.label}</span>
                  <span className="device-actions-unavailable" aria-hidden="true">待接入</span>
                </button>
              ))}
            </div>
          </section>
        ))}
      </aside>
    </div>
  )
}

export default DeviceActionSidebar
