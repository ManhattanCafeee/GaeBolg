<script setup lang="ts">
import type Konva from 'konva'
import { v4 as uuidv4 } from 'uuid'
import type { CircleShape, DrawingMode, GeometryData, RectShape, ShapeData } from '../../types'

const props = defineProps<{ drawingColor?: string }>()
const emit = defineEmits<{ select: [id: string | null] }>()

// Use the defined types
const shapes = defineModel<ShapeData[]>('modelValue', { default: [] })
const mode = defineModel<DrawingMode>('mode', { default: 'select' })

// Assume useKonvaContext returns the correct Ref types
const { world, mouse } = useKonvaContext()

// --- Drawing state ---
const drawState = reactive({
  active: false,
  start: { x: 0, y: 0 },
})

// Define the strategy interface
interface ShapeStrategy<T extends ShapeData> {
  getGeometry(start: { x: number; y: number }, current: { x: number; y: number }): Partial<T>
  normalize(node: Konva.Node, base: T): Partial<T>
  isValid(geometry: Partial<T>): boolean
}

// Strategy implementation map
const ShapeStrategies: Record<'rect' | 'circle', ShapeStrategy<ShapeData>> = {
  rect: {
    getGeometry(start, current) {
      const w = current.x - start.x
      const h = current.y - start.y
      return {
        x: w < 0 ? current.x : start.x,
        y: h < 0 ? current.y : start.y,
        width: Math.abs(w),
        height: Math.abs(h),
        rotation: 0,
      }
    },
    normalize(node, base) {
      const rectNode = node as Konva.Rect
      return {
        width: Math.max(5, base.width * rectNode.scaleX()),
        height: Math.max(5, base.height * rectNode.scaleY()),
      }
    },
    isValid(g) {
      return (g.width ?? 0) >= 5 && (g.height ?? 0) >= 5
    },
  } as ShapeStrategy<RectShape>,
  circle: {
    getGeometry(start, current) {
      const dx = current.x - start.x
      const dy = current.y - start.y
      return {
        x: start.x,
        y: start.y,
        radius: Math.sqrt(dx * dx + dy * dy),
        rotation: 0,
      }
    },
    normalize(node, base) {
      const circleNode = node as Konva.Circle
      return {
        radius: Math.max(2, base.radius * circleNode.scaleX()),
      }
    },
    isValid(g) {
      return (g.radius ?? 0) >= 2
    },
  } as ShapeStrategy<CircleShape>,
}

// Compute the preview shape (Ghost)
// The return type must be compatible with the Konva config object
const ghostConfig = computed(
  (): (GeometryData & { stroke: string; strokeWidth: number; listening: boolean }) | null => {
    if (mode.value === 'select' || !drawState.active) return null

    const strategy = ShapeStrategies[mode.value]
    const geometry = strategy.getGeometry(drawState.start, mouse.world.value)

    return {
      x: 0,
      y: 0,
      rotation: 0, // default value to avoid null
      ...geometry,
      stroke: props.drawingColor || 'yellow',
      strokeWidth: 2,
      listening: false,
    }
  },
)

// --- Selection state ---
// The Transformer type is Konva.Transformer
const transformerRef = useTemplateRef<Konva.Transformer>('transformerRef')

const updateSelection = (nodes: Konva.Node[]) => {
  // Accessing the Konva instance requires .getNode() (if it is a vue-konva component ref)
  // or use it directly if transformerRef is bound to a Konva instance
  // Here we assume the ref binds to a vue-konva component instance, which usually has a getNode() method
  const tr = transformerRef.value?.getNode?.() as Konva.Transformer | undefined

  if (tr) {
    tr.nodes(nodes)
    tr.getLayer()?.batchDraw()
  }
  emit('select', nodes[0]?.id() ?? null)
}

// ==========================================
// 3. Event handling (Controller)
// ==========================================

const onBoardMouseDown = (e: Konva.KonvaEventObject<MouseEvent>) => {
  if (e.evt.button !== 0) return

  if (mode.value === 'select') {
    updateSelection([])
    return
  }

  e.evt.stopPropagation()
  drawState.active = true
  drawState.start = { ...mouse.world.value }
}

const onBoardMouseUp = () => {
  if (!drawState.active) return

  const config = ghostConfig.value
  const currentMode = mode.value

  // Type guard: ensure mode is not 'select'
  if (currentMode !== 'select' && config) {
    const strategy = ShapeStrategies[currentMode]

    // config here contains many properties; we need to assert it matches a Partial of the specific shape
    if (strategy.isValid(config)) {
      // Build new data, leveraging the Discriminated Unions feature
      let newShape: ShapeData

      const commonProps = {
        id: uuidv4(),
        x: config.x,
        y: config.y,
        rotation: 0,
        stroke: props.drawingColor,
      }

      if (currentMode === 'rect') {
        newShape = {
          ...commonProps,
          type: 'rect',
          width: config.width!, // sure the rect strategy returns width
          height: config.height!,
        }
      } else {
        newShape = {
          ...commonProps,
          type: 'circle',
          radius: config.radius!, // sure the circle strategy returns radius
        }
      }

      shapes.value = [...shapes.value, newShape]
    }
  }
  drawState.active = false
}

// Select the shape
const onShapeDown = (e: Konva.KonvaEventObject<MouseEvent>) => {
  if (e.evt.button !== 0) return

  if (mode.value !== 'select') return
  e.cancelBubble = true
  updateSelection([e.target])
}

// Transform end
const onTransformEnd = (e: Konva.KonvaEventObject<Event>, item: ShapeData) => {
  const node = e.target // node here is Konva.Node
  const currentMode = item.type // 'rect' | 'circle'
  const strategy = ShapeStrategies[currentMode]

  // 1. Base transform
  const baseTransform = {
    x: node.x(),
    y: node.y(),
    rotation: node.rotation(),
  }

  // 2. Normalize (TS knows item is ShapeData and the strategy matches)
  const normalized = strategy.normalize(node, item)

  // 3. Update the array
  const index = shapes.value.findIndex((s) => s.id === item.id)
  if (index > -1) {
    const newShapes = [...shapes.value]
    // Force a type merge; TS sometimes cannot infer the union type after spread, so an assert is needed
    newShapes[index] = { ...item, ...baseTransform, ...normalized } as ShapeData
    shapes.value = newShapes
  }

  // 4. Reset Scale
  node.scaleX(1)
  node.scaleY(1)
}
</script>

<template>
  <v-group>
    <!-- Background layer -->
    <v-rect
      :config="{
        width: world.size.value.width,
        height: world.size.value.height,
        fill: 'transparent',
        listening: true,
      }"
      @mousedown="onBoardMouseDown"
      @mouseup="onBoardMouseUp"
    />

    <!-- Existing shapes -->
    <template v-for="item in shapes" :key="item.id">
      <component
        :is="item.type === 'rect' ? 'v-rect' : 'v-circle'"
        :config="{
          ...item,
          draggable: mode === 'select',
          stroke: item.stroke || drawingColor || 'yellow',
          strokeWidth: 2,
          name: 'vision-shape',
          listening: mode === 'select',
        }"
        @mousedown="onShapeDown"
        @transformend="(e: any) => onTransformEnd(e, item)"
        @dragend="(e: any) => onTransformEnd(e, item)"
        @mouse.middle.prevent
      />
    </template>

    <!-- Preview shape -->
    <component
      :is="mode === 'rect' ? 'v-rect' : 'v-circle'"
      v-if="ghostConfig && mode !== 'select'"
      :config="ghostConfig"
    />

    <!-- Transformer -->
    <v-transformer
      ref="transformerRef"
      :config="{
        anchorSize: 9,
        borderStroke: '#00ff00',
        borderDash: [4, 4],
        keepRatio: false,
      }"
    />
  </v-group>
</template>
