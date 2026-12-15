import type { DialogOptions } from 'naive-ui'

export const naiveDialogOptionPresets = {
  upload: <DialogOptions>{
    title: 'Upload File',
    content: 'Confirm upload?',
    type: 'info',
  },
  delete: <DialogOptions>{
    title: 'Delete Data',
    content: 'Confirm delete?',
    type: 'error',
  },
  warning: <DialogOptions>{
    title: 'Warning',
    content: 'Confirm the action?',
    type: 'warning',
  },
  save: <DialogOptions>{
    title: 'Save Data',
    content: 'Confirm save?',
    type: 'info',
  },
  submit: <DialogOptions>{
    title: 'Submit Data',
    content: 'Confirm submit?',
    type: 'info',
  },
  confirm: <DialogOptions>{
    title: 'Confirm Action',
    content: 'Confirm the action?',
    type: 'info',
  },
  logout: <DialogOptions>{
    title: 'Sign Out',
    content: 'Confirm sign out?',
    type: 'warning',
  },
  resetPwd: <DialogOptions>{
    title: 'Reset Password',
    content: 'All signed-in devices will be signed out after reset. Confirm reset?',
    type: 'warning',
  },
}

export function naiveCreateDialog(options: DialogOptions) {
  const { dialog } = useNaiveApi()
  const result = dialog.create({
    class: 'border-card',
    transformOrigin: 'center',
    negativeText: 'Cancel',
    positiveText: 'Confirm',
    maskClosable: true,
    ...options,
    onNegativeClick: (e) => {
      options?.onNegativeClick?.(e)
      // message.info(T.canceled)
    },
    onPositiveClick: (e) => {
      if (!options.onPositiveClick) return
      result.loading = true
      options.onPositiveClick(e)
      result.loading = false
    },
    onEsc: () => {
      options?.onClose?.()
      // message.info(T.canceled)
    },
    onClose: () => {
      options?.onClose?.()
      // message.info(T.canceled)
    },
    onMaskClick: (_e) => {
      options?.onClose?.()
      // message.info(T.canceled)
    },
  })
  return result
}

export function naiveShowDialog(options: Omit<DialogOptions, 'onEsc' | 'onMaskClick'>) {
  return new Promise((resolve, reject) =>
    naiveCreateDialog({
      ...options,
      onPositiveClick(event) {
        options?.onPositiveClick?.(event)
        resolve(undefined)
      },
      onNegativeClick(event) {
        options?.onNegativeClick?.(event)
        reject(new AbortError())
      },
      onClose() {
        options?.onClose?.()
        reject(new AbortError())
      },
    }),
  )
}
