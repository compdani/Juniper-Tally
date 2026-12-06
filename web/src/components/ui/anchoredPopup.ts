export function positionPopup(
  anchor: HTMLElement,
  popup: HTMLElement,
  { minWidth, maxHeight, above = false, end = false }: {
    minWidth: number
    maxHeight: number
    above?: boolean
    end?: boolean
  },
): void {
  const margin = 8
  const gap = 4
  const viewport = window.visualViewport
  const viewportLeft = viewport?.offsetLeft ?? 0
  const viewportTop = viewport?.offsetTop ?? 0
  const viewportRight = viewportLeft + (viewport?.width ?? document.documentElement.clientWidth)
  const viewportBottom = viewportTop + (viewport?.height ?? document.documentElement.clientHeight)
  const bounds = anchor.getBoundingClientRect()
  const width = Math.max(0, Math.min(Math.max(bounds.width, minWidth), viewportRight - viewportLeft - 2 * margin))
  const left = end ? bounds.right - width : bounds.left
  const below = Math.max(0, viewportBottom - Math.max(bounds.bottom, viewportTop) - gap - margin)
  const before = Math.max(0, Math.min(bounds.top, viewportBottom) - viewportTop - gap - margin)
  const visible = bounds.bottom > viewportTop && bounds.top < viewportBottom &&
    bounds.right > viewportLeft && bounds.left < viewportRight

  popup.style.width = `${width}px`
  const desiredHeight = Math.min(maxHeight, popup.scrollHeight + popup.offsetHeight - popup.clientHeight)
  const preferAbove = above ? before >= desiredHeight || before >= below : below < desiredHeight && before > below
  popup.style.left = `${Math.max(viewportLeft + margin, Math.min(left, viewportRight - width - margin))}px`
  popup.style.top = preferAbove ? '' : `${Math.max(bounds.bottom + gap, viewportTop + margin)}px`
  popup.style.bottom = preferAbove ? `${window.innerHeight - Math.min(bounds.top - gap, viewportBottom - margin)}px` : ''
  popup.style.maxHeight = `${Math.min(maxHeight, preferAbove ? before : below)}px`
  popup.style.visibility = visible ? '' : 'hidden'
}

export function followPopup(popup: HTMLElement, position: () => void): () => void {
  const viewport = window.visualViewport
  const followScroll = (event: Event) => {
    if (!(event.target instanceof Node && popup.contains(event.target))) position()
  }
  window.addEventListener('scroll', followScroll, true)
  window.addEventListener('resize', position)
  viewport?.addEventListener('scroll', position)
  viewport?.addEventListener('resize', position)
  return () => {
    window.removeEventListener('scroll', followScroll, true)
    window.removeEventListener('resize', position)
    viewport?.removeEventListener('scroll', position)
    viewport?.removeEventListener('resize', position)
  }
}
