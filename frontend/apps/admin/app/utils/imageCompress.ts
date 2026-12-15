/**
 * Image compression utility: longest edge ≤ maxEdge (default 1280), outputs JPEG q0.8,
 * fills a white background (transparent PNG → white).
 * Small images are also re-encoded to JPEG (uniform format, strips EXIF). Never upscales or crops.
 */

async function loadBitmap(file: File): Promise<ImageBitmap | HTMLImageElement> {
  if (typeof createImageBitmap === 'function') {
    try {
      return await createImageBitmap(file, { imageOrientation: 'from-image' })
    } catch {
      // Fall back to an Image element (the browser applies EXIF orientation when drawing)
    }
  }
  return new Promise<HTMLImageElement>((resolve, reject) => {
    const img = new Image()
    const url = URL.createObjectURL(file)
    img.onload = () => resolve(img)
    img.onerror = () => {
      URL.revokeObjectURL(url)
      reject(new Error('Image decode failed'))
    }
    img.src = url
  })
}

function drawToCanvas(source: ImageBitmap | HTMLImageElement, canvas: HTMLCanvasElement, maxEdge: number): void {
  const w = source.width || (source as HTMLImageElement).naturalWidth
  const h = source.height || (source as HTMLImageElement).naturalHeight
  const scale = Math.min(1, maxEdge / Math.max(w, h))
  canvas.width = Math.max(1, Math.round(w * scale))
  canvas.height = Math.max(1, Math.round(h * scale))
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('Failed to create canvas context')
  ctx.fillStyle = '#fff'
  ctx.fillRect(0, 0, canvas.width, canvas.height)
  ctx.drawImage(source, 0, 0, canvas.width, canvas.height)
}

export async function compressImage(file: File, maxEdge = 1280, quality = 0.8): Promise<File> {
  const source = await loadBitmap(file)
  try {
    const canvas = document.createElement('canvas')
    drawToCanvas(source, canvas, maxEdge)
    const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, 'image/jpeg', quality))
    if (!blob) throw new Error('Image encode failed')
    const base = file.name.replace(/\.[^.]+$/, '')
    return new File([blob], `${base || 'image'}.jpg`, { type: 'image/jpeg' })
  } finally {
    if (source instanceof ImageBitmap) source.close()
    else if (source.src) URL.revokeObjectURL(source.src)
  }
}
