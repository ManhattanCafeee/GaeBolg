export interface Attachment {
  preview: string
  url: string
  note: string
}

export function useAttachmentUpload() {
  const attachments = ref<Attachment[]>([])
  const uploading = ref(false)
  const imgInput = ref<HTMLInputElement>()

  async function upload(event: Event) {
    const input = event.target as HTMLInputElement
    const file = input.files?.[0]
    if (!file) return
    uploading.value = true
    try {
      const resp = await useOssUpload('allocation').uploadImage(file)
      attachments.value.push({ preview: resp.preview, url: resp.preview, note: '' })
    } catch (err: unknown) {
      const notify = useNotify()
      notify.apiError(err, 'Image upload failed')
    } finally {
      uploading.value = false
      input.value = ''
    }
  }

  function remove(idx: number) {
    attachments.value.splice(idx, 1)
  }

  return { attachments, uploading, imgInput, upload, remove }
}
