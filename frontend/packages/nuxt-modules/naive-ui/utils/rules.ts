/* eslint-disable @typescript-eslint/no-explicit-any */
import dayjs from 'dayjs'
import type { FormItemRule } from 'naive-ui'

// eslint-disable-next-line @typescript-eslint/no-explicit-any
const ensureValid = (fn: (_: FormItemRule, value: any) => boolean): FormItemRule['validator'] => {
  return (_, value) => {
    if (value === null || value === undefined) return true
    return fn(_, value)
  }
}

export const naiveRulePresets = {
  length: (opts: { min?: number; max?: number }): FormItemRule => {
    if (opts.min !== undefined && opts.max !== undefined)
      return {
        validator: ensureValid((_, value) => value.length >= opts.min! && value.length <= opts.max!),
        message: `Length must be between ${opts.min} and ${opts.max}`,
        trigger: ['blur'],
      }
    if (opts.max !== undefined)
      return {
        validator: ensureValid((_, value) => value.length <= opts.max!),
        message: `Length must not exceed ${opts.max}`,
        trigger: ['blur'],
      }
    if (opts.min !== undefined)
      return {
        validator: ensureValid((_, value) => value.length >= opts.min!),
        message: `Length must be greater than ${opts.min}`,
        trigger: ['blur'],
      }
    throw new Error('min or max must be provided')
  },
  textLength: (opts: { min?: number; max?: number }): FormItemRule => {
    if (opts.min !== undefined && opts.max !== undefined)
      return {
        pattern: new RegExp(`^.{${opts.min},${opts.max}}$`),
        message: `Length must be between ${opts.min} and ${opts.max}`,
        trigger: ['blur'],
      }
    if (opts.max !== undefined)
      return {
        pattern: new RegExp(`^.{0,${opts.max}}$`),
        message: `Must not exceed ${opts.max} characters`,
        trigger: ['blur'],
      }
    if (opts.min !== undefined)
      return {
        pattern: new RegExp(`^.{${opts?.min},}$`),
        message: `At least ${opts.min} characters required`,
        trigger: ['blur'],
      }
    throw new Error('min or max must be provided')
  },
  date: (): FormItemRule => ({
    validator: ensureValid((_, value) => value === null || dayjs(value).startOf('day') <= dayjs().startOf('day')),
    message: 'Date must not be later than today',
    trigger: ['input', 'blur'],
  }),
  datetime: (): FormItemRule => ({
    validator: ensureValid((_, value) => value === null || dayjs(value) <= dayjs()),
    message: 'Time must not be later than now',
    trigger: ['input', 'blur'],
  }),
  posNumber: (): FormItemRule => ({
    validator: ensureValid((_, value: number) => value >= 0),
    message: 'Must be greater than or equal to 0',
    trigger: ['input', 'blur'],
  }),
  notUndefined: (): FormItemRule => ({
    validator: (_, value) => value !== undefined,
    message: 'Must not be empty',
    trigger: ['blur'],
  }),
  notNull: (): FormItemRule => ({
    validator: (_, value) => value !== null,
    message: 'Must not be empty',
    trigger: ['blur'],
  }),
  required: (): FormItemRule => ({ validator: (_, value) => !!value, message: 'Must not be empty', trigger: ['blur'] }),
  number: (opts: { min?: number; max?: number }): FormItemRule => {
    if (opts.min !== undefined && opts.max !== undefined)
      return {
        validator: ensureValid((_, value) => value >= opts.min! && value <= opts.max!),
        message: `Value must be between ${opts.min} and ${opts.max}`,
        trigger: ['blur'],
      }
    if (opts.max !== undefined)
      return {
        validator: ensureValid((_, value) => value <= opts.max!),
        message: `Value must not exceed ${opts.max}`,
        trigger: ['blur'],
      }
    if (opts.min !== undefined)
      return {
        validator: ensureValid((_, value) => value >= opts.min!),
        message: `Value must be greater than ${opts.min}`,
        trigger: ['blur'],
      }
    throw new Error('min or max must be provided')
  },
  pattern: (opts: { pattern: string | RegExp }): FormItemRule => {
    return {
      pattern: opts.pattern instanceof RegExp ? opts.pattern : new RegExp(opts.pattern!),
      message: 'Invalid input format',
      trigger: ['blur'],
    }
  },
}
