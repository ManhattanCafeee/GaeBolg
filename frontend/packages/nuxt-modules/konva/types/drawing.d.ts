// 1. Base shape properties
export interface BaseShape {
  id: string
  x: number
  y: number
  rotation: number
  stroke?: string
  strokeWidth?: number
}

// 2. Rect-specific properties
export interface RectShape extends BaseShape {
  type: 'rect'
  width: number
  height: number
  // A rect never has radius
}

// 3. Circle-specific properties
export interface CircleShape extends BaseShape {
  type: 'circle'
  radius: number
  // A circle never has width/height
}

// 4. Union type (key!)
export type ShapeData = RectShape | CircleShape

// 5. Drawing mode
export type DrawingMode = 'select' | 'rect' | 'circle'

// 6. Geometry data interface (pure data used during calculations)
export interface GeometryData {
  x: number
  y: number
  rotation: number
  width?: number
  height?: number
  radius?: number
}
