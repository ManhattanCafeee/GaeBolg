import type Konva from 'konva'

export type Size = { width: number; height: number }
export type Point = { x: number; y: number }

// The transform matrix only contains position and scale; size is determined by World Size
export type Transform = Point & { scale: number }

export type MouseButton = 'middle' | 'left' | 'right'

export type Modifier = 'ctrl' | 'meta' | 'shift'

export type InteractionConfig = {
  zoomKey?: Modifier | null // null means direct wheel zoom
  panButton?: MouseButton[]
  minScale?: number
  maxScale?: number
}

export type KonvaMouseEvent = Konva.KonvaPointerEvent & { evt: PointerEvent }
export type KonvaWheelEvent = Konva.KonvaPointerEvent & { evt: WheelEvent }

// Event callback types
type PointerCallback = (e: KonvaMouseEvent) => void
type WheelCallback = (e: KonvaWheelEvent) => void

export type KonvaCtxEvents = {
  resize: () => void
  mousemove: PointerCallback
  mouseenter: PointerCallback
  mouseleave: PointerCallback
  mousedown: PointerCallback
  mouseup: PointerCallback
  wheel: WheelCallback
}

export type KonvaCtxMeta = object

export type KonvaFitMode = 'auto' | 'manual'

export type KonvaContext = ReturnType<(typeof import('../composables/konvaContext'))['defineKonvaContext']>
