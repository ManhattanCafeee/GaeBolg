/**
 * Image compression: longest edge ≤ maxEdge (1280), output JPEG at q0.8, padded onto a white background (transparent PNG → white background).
 * H5: canvas → Blob → File (uni.uploadFile supports File objects on H5)
 * MP-WEIXIN: ≤1280 uses wx.compressImage (quality 80) directly; >1280 scales via a hidden <canvas type="2d"> in the component, then canvasToTempFilePath
 * Small images are re-encoded as well (uniform format, EXIF stripped). Never upscaled or cropped.
 */

export interface CompressCanvasNode {
  node: WechatMiniprogram.Canvas
}

export interface CompressOptions {
  getCanvas?: () => Promise<CompressCanvasNode>
}

async function requireCanvasNode(opts: CompressOptions): Promise<CompressCanvasNode> {
  const getCanvas = opts.getCanvas
  if (!getCanvas)
    throw new Error('Missing canvas node (getCanvas)')
  return getCanvas()
}

export function useImageCompress(opts: CompressOptions = {}) {
  // #ifdef H5
  function loadBitmap(blob: Blob): Promise<ImageBitmap | HTMLImageElement> {
    if (typeof createImageBitmap === 'function') {
      return createImageBitmap(blob, { imageOrientation: 'from-image' }).catch(() =>
        loadImageBitmapFallback(blob),
      )
    }
    return loadImageBitmapFallback(blob)
  }

  function loadImageBitmapFallback(blob: Blob): Promise<HTMLImageElement> {
    return new Promise((resolve, reject) => {
      const img = new Image()
      img.onload = () => resolve(img)
      img.onerror = () => reject(new Error('Image decode failed'))
      img.src = URL.createObjectURL(blob)
    })
  }
  // #endif

  async function compress(src: string | File, maxEdge = 1280, quality = 0.8): Promise<string | File> {
    // #ifdef H5
    const blob = src instanceof File ? src : await (await fetch(src)).blob()
    const source = await loadBitmap(blob)
    try {
      const w = (source as ImageBitmap).width || (source as HTMLImageElement).naturalWidth
      const h = (source as ImageBitmap).height || (source as HTMLImageElement).naturalHeight
      const scale = Math.min(1, maxEdge / Math.max(w, h))
      const canvas = document.createElement('canvas')
      canvas.width = Math.max(1, Math.round(w * scale))
      canvas.height = Math.max(1, Math.round(h * scale))
      const ctx = canvas.getContext('2d')
      if (!ctx)
        throw new Error('Failed to create canvas context')
      ctx.fillStyle = '#fff'
      ctx.fillRect(0, 0, canvas.width, canvas.height)
      ctx.drawImage(source, 0, 0, canvas.width, canvas.height)
      const out = await new Promise<Blob | null>(resolve =>
        canvas.toBlob(resolve, 'image/jpeg', quality),
      )
      if (!out)
        throw new Error('Image encode failed')
      const name = src instanceof File ? src.name.replace(/\.[^.]+$/, '') : 'image'
      return new File([out], `${name || 'image'}.jpg`, { type: 'image/jpeg' })
    }
    finally {
      if (source instanceof ImageBitmap)
        source.close()
      else if ((source as HTMLImageElement).src)
        URL.revokeObjectURL((source as HTMLImageElement).src)
    }
    // #endif

    // #ifdef MP-WEIXIN
    const info = await uni.getImageInfo({ src: src as string })
    if (Math.max(info.width, info.height) <= maxEdge) {
      // Within limit: compress quality only
      const res = await uni.compressImage({ src: src as string, quality: Math.round(quality * 100) })
      return res.tempFilePath
    }
    // Over limit: scale via hidden canvas, then export jpg
    const { node } = await requireCanvasNode(opts)
    const ctx = node.getContext('2d')
    if (!ctx || !('fillRect' in ctx))
      throw new Error('Canvas 2D context unavailable')
    const img = await new Promise<WechatMiniprogram.Image>((resolve, reject) => {
      const image = node.createImage()
      image.onload = () => resolve(image)
      image.onerror = () => reject(new Error('Image decode failed'))
      image.src = src as string
    })
    const scale = Math.min(1, maxEdge / Math.max(img.width, img.height))
    node.width = Math.max(1, Math.round(img.width * scale))
    node.height = Math.max(1, Math.round(img.height * scale))
    ctx.fillStyle = '#fff'
    ctx.fillRect(0, 0, node.width, node.height)
    ctx.drawImage(img, 0, 0, node.width, node.height)
    const res = await new Promise<WechatMiniprogram.CanvasToTempFilePathSuccessCallbackResult>(
      (resolve, reject) => {
        wx.canvasToTempFilePath({
          canvas: node,
          fileType: 'jpg',
          quality,
          success: resolve,
          fail: reject,
        })
      },
    )
    return res.tempFilePath
    // #endif
  }

  return { compress }
}
