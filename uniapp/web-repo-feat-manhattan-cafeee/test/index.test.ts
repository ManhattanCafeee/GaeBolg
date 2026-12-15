import { describe, expect, it } from 'vitest'
import { ApiError } from '@/api/generated/error'
import { LoginPath, PP, TAB_PATHS } from '@/router/config'

describe('skeleton router config', () => {
  it('exposes the login path constant', () => {
    expect(LoginPath).toBe('/pages/login/index')
    expect(LoginPath).toBe(PP.login)
  })

  it('defines the three skeleton routes', () => {
    expect(PP.login).toBe('/pages/login/index')
    expect(PP.staff.index).toBe('/pages/staff/index')
    expect(PP.staff.profile).toBe('/pages/staff/profile')
  })

  it('lists both tab pages in TAB_PATHS', () => {
    expect(TAB_PATHS).toEqual([PP.staff.index, PP.staff.profile])
  })
})

describe('apiError', () => {
  it('carries code, message and optional data', () => {
    const err = new ApiError('err.test', 'Something failed', { id: 1 })
    expect(err).toBeInstanceOf(Error)
    expect(err.name).toBe('ApiError')
    expect(err.code).toBe('err.test')
    expect(err.message).toBe('Something failed')
    expect(err.data).toEqual({ id: 1 })
  })

  it('defaults data to undefined', () => {
    const err = new ApiError('err.test', 'Something failed')
    expect(err.data).toBeUndefined()
  })
})
