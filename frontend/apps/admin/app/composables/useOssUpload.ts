/**
 * OSS presigned direct upload (server-signed PUT URL):
 * compress → Oss__ticket for a presigned URL → fetch PUT to OSS → Oss__confirm registers the media record → {filename, preview}
 */
import type { TicketIn, TicketOut } from '@ws/apisdk/lib/api/globals'
import { compressImage } from '~/utils/imageCompress'

const IMG_SUFFIXES = ['.jpg', '.jpeg', '.png', '.webp']
const VID_SUFFIXES = ['.mp4']

function checkSuffix(name: string, allowed: string[]): void {
  const suffix = name.slice(name.lastIndexOf('.')).toLowerCase()
  if (!allowed.includes(suffix)) {
    throw new Error(`Unsupported file type ${suffix || '(no extension)'}; only ${allowed.join('/')} is supported`)
  }
}

async function putToOss(ticket: TicketOut, body: Blob): Promise<void> {
  // Content-Type is signed into the presigned URL by the server and must match (OSS V1 signature validation)
  const res = await fetch(ticket.url, {
    method: 'PUT',
    headers: { 'Content-Type': ticket.content_type },
    body,
  })
  if (!res.ok) {
    const text = await res.text().catch(() => '')
    throw new Error(`OSS upload failed (${res.status})${text ? `: ${text.slice(0, 200)}` : ''}`)
  }
}

export function useOssUpload(module: TicketIn['module'] = 'media') {
  async function uploadImage(file: File): Promise<{ filename: string; preview: string }> {
    // Validate against the original extension before compressing (compressed output is always .jpg;
    // otherwise GIF etc. would be silently converted to a static JPEG and bypass the whitelist)
    checkSuffix(file.name, IMG_SUFFIXES)
    const compressed = await compressImage(file)
    const ticket = await Apis.aRootOss
      .Oss__ticket({
        data: { filename: compressed.name, type: 'img', module },
      })
      .send()
    await putToOss(ticket, compressed)
    const resp = await Apis.aRootOss
      .Oss__confirm({
        data: { key: ticket.key, original_name: file.name },
      })
      .send()
    return { filename: resp.filename, preview: resp.preview }
  }

  async function uploadVideo(file: File): Promise<{ filename: string; preview: string }> {
    checkSuffix(file.name, VID_SUFFIXES)
    const ticket = await Apis.aRootOss
      .Oss__ticket({
        data: { filename: file.name, type: 'vid', module },
      })
      .send()
    await putToOss(ticket, file)
    const resp = await Apis.aRootOss
      .Oss__confirm({
        data: { key: ticket.key, original_name: file.name },
      })
      .send()
    return { filename: resp.filename, preview: resp.preview }
  }

  return { uploadImage, uploadVideo }
}
