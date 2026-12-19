import { useCallback, useEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { X } from 'lucide-react';
import type { Point, Size } from './floating-position';
import { clampFloatingPosition } from './floating-position';
import {
  FLOATING_BASE_Z, floatingStorageKey, isFloatingKey, nextFloatingZ,
  resolveFloatingPoint, stepFloatingPoint,
} from './device-floating';
import type { FloatingId } from './device-floating';
import './device-floating.css';

let globalTopZ = FLOATING_BASE_Z;

type Props = {
  id: FloatingId;
  title: string;
  icon?: ReactNode;
  headerContent?: ReactNode;
  scope: string;
  size: Size;
  initial: Point;
  onClose: () => void;
  children: ReactNode;
  testId?: string;
  placement?: 'center' | 'left' | 'right';
};

function viewport(): Size {
  if (typeof window === 'undefined') return { width: 1280, height: 800 };
  return { width: window.innerWidth, height: window.innerHeight };
}

/**
 * Draggable windows for the device control page: pointer drag, keyboard nudging,
 * position memory per account, and always-clamped bounds. Purely presentation —
 * callers own the content, so unconnected panels stay visibly unconnected.
 */
function fitFloatingSize(size: Size, view: Size): Size {
  return { width: Math.min(size.width, view.width - 24), height: Math.min(size.height, view.height - 64) };
}

export default function FloatingPanel({ id, title, icon, headerContent, scope, size, onClose, children, testId, placement = 'center' }: Props) {
  const storageKey = floatingStorageKey(scope, id);
  const [position, setPosition] = useState<Point>(() => {
    // No saved position: side-by-side pair around the centre (left / right) or centred.
    const view = viewport();
    const fitted = fitFloatingSize(size, view);
    const gap = 16;
    const x = placement === 'left'
      ? Math.round(view.width / 2 - fitted.width - gap / 2)
      : placement === 'right'
        ? Math.round(view.width / 2 + gap / 2)
        : Math.round((view.width - fitted.width) / 2);
    const y = placement === 'center' ? Math.round((view.height - fitted.height) / 2) : 48;
    return resolveFloatingPoint(null, { x, y }, fitted, view);
  });
  const [zIndex, setZIndex] = useState(() => (globalTopZ += 1));
  const positionRef = useRef(position);
  positionRef.current = position;
  const dragRef = useRef<{ pointerId: number; startX: number; startY: number; origin: Point } | null>(null);

  const raise = useCallback(() => {
    setZIndex(current => {
      const top = (globalTopZ = nextFloatingZ(globalTopZ, current));
      return top;
    });
  }, []);

  const persist = useCallback((point: Point) => {
    try {
      window.localStorage.setItem(storageKey, JSON.stringify(point));
    } catch {
      // Layout memory is a convenience; a blocked storage quota must not break the page.
    }
  }, [storageKey]);

  useEffect(() => {
    const onResize = () => {
      const view = viewport();
      const next = clampFloatingPosition(positionRef.current, fitFloatingSize(size, view), view);
      setPosition(next);
      persist(next);
    };
    onResize();
    window.addEventListener('resize', onResize);
    return () => window.removeEventListener('resize', onResize);
  }, [persist, size]);

  const onPointerDown = (event: React.PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0 || (event.target as Element).closest('button')) return;
    raise();
    dragRef.current = {
      pointerId: event.pointerId,
      startX: event.clientX,
      startY: event.clientY,
      origin: positionRef.current,
    };
    event.currentTarget.setPointerCapture?.(event.pointerId);
  };

  const onPointerMove = (event: React.PointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;
    if (!drag || drag.pointerId !== event.pointerId) return;
    const view = viewport();
    setPosition(clampFloatingPosition({
      x: drag.origin.x + (event.clientX - drag.startX),
      y: drag.origin.y + (event.clientY - drag.startY),
    }, fitFloatingSize(size, view), view));
  };

  const onPointerUp = (event: React.PointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;
    if (!drag || drag.pointerId !== event.pointerId) return;
    dragRef.current = null;
    event.currentTarget.releasePointerCapture?.(event.pointerId);
    persist(positionRef.current);
  };

  const onKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    if (event.target !== event.currentTarget || !isFloatingKey(event.key)) return;
    event.preventDefault();
    const view = viewport();
    const next = stepFloatingPoint(positionRef.current, event.key, event.shiftKey, fitFloatingSize(size, view), view);
    setPosition(next);
    persist(next);
  };

  return <section
    className="device-floating"
    data-testid={testId ?? `floating-${id}`}
    data-floating-id={id}
    role="dialog"
    aria-label={title}
    style={{ left: position.x, top: position.y, width: size.width, zIndex }}
    onPointerDownCapture={raise}
  >
    <header
      className="device-floating-head"
      tabIndex={0}
      aria-label={`拖动${title}窗口，方向键微调`}
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={onPointerUp}
      onPointerCancel={onPointerUp}
      onKeyDown={onKeyDown}
    >
      <span className="device-floating-title">{icon}{title}</span>
      {headerContent}
      <button type="button" className="device-floating-close" aria-label={`关闭${title}窗口`} onClick={onClose}><X size={15}/></button>
    </header>
    <div className="device-floating-body">{children}</div>
  </section>;
}
