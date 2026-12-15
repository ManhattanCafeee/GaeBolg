import type { TicketIn } from '@/api/generated/globals'
/**
 * OSS presigned direct upload (server-signed PUT URL):
 * compress → Oss__ticket for a presigned URL → direct PUT (H5 fetch / MP readFile+uni.request) → Oss__confirm to register → {filename, preview}
 */
import Apis from '@/api/generated'
import { type CompressOptions, useImageCompress } from '@/composables/useImageCompress'

interface UploadResult {
  filename: string
  preview: string
}

export function useOssUpload(opts: CompressOptions & { module?: TicketIn['module'] } = {}) {
  const { compress } = useImageCompress(opts)
  const module = opts.module ?? 'media'

  async function uploadImage(src: string | File, originalName?: string): Promise<UploadResult> {
    const compressed = await compress(src)
    // Ticket filename is always .jpg: compressed output is always JPEG on every platform
    const ticket = await Apis.aRootOss.Oss__ticket({ data: { filename: 'image.jpg', type: 'img', module } })

    // #ifdef H5
    const body = compressed instanceof File ? compressed : await (await fetch(compressed)).blob()
    // Content-Type is already signed into the presigned URL by the server and must match it (OSS V1 signature validation)
    const res = await fetch(ticket.url, { method: 'PUT', headers: { 'Content-Type': ticket.content_type }, body })
    if (!res.ok) {
      throw new Error(`OSS upload failed (${res.status})`)
    }
    // #endif
    // #ifdef MP-WEIXIN
    // wx.request only supports string/object/ArrayBuffer bodies; read the local file into an ArrayBuffer first, then PUT
    // (readFile defaults to reading as an ArrayBuffer when no encoding is passed)
    const buf = await new Promise<ArrayBuffer>((resolve, reject) => {
      uni.getFileSystemManager().readFile({
        filePath: compressed as string,
        success: res => resolve(res.data as ArrayBuffer),
        fail: err => reject(new Error(err?.errMsg || 'Failed to read file')),
      })
    })
    await new Promise<void>((resolve, reject) => {
      uni.request({
        url: ticket.url,
        method: 'PUT',
        data: buf,
        header: { 'Content-Type': ticket.content_type },
        success: (res) => {
          if (res.statusCode === 200) {
            resolve()
          }
          else {
            reject(new Error(`OSS upload failed (${res.statusCode})`))
          }
        },
        fail: (err) => {
          reject(new Error(err?.errMsg || 'OSS upload failed'))
        },
      })
    })
    // #endif
    // #ifndef H5
    // #ifndef MP-WEIXIN
    // Other platforms (app-plus/mp-alipay, etc.): the compression pipeline only supports H5/MP-WEIXIN,
    // fail explicitly instead of silently skipping PUT and still registering a phantom media record via confirm
    throw new Error('Image upload not supported on this platform')
    // #endif
    // #endif

    const resp = await Apis.aRootOss.Oss__confirm({ data: { key: ticket.key, original_name: originalName || 'image.jpg' } })
    return { filename: resp.filename, preview: resp.preview }
  }

  return { uploadImage }
}
