/* eslint-disable @typescript-eslint/no-explicit-any */
/* eslint-disable @typescript-eslint/unified-signatures */
import type Types from './globals'
import { defu } from 'defu'

export type DeepRequired<T> = T extends object
  ? { [K in keyof T]-?: T[K] extends (infer U)[] ? DeepRequired<U>[] : T[K] extends object ? DeepRequired<T[K]> : T[K] }
  : T

export type DeepNotNull<T> = T extends object
  ? { [K in keyof T]-?: T[K] extends (infer U)[] ? DeepNotNull<U>[] : T[K] extends object ? DeepNotNull<T[K]> : NonNullable<T[K]> }
  : NonNullable<T>

type DefineFullFn<T> = {
  (): DeepRequired<T>
  (input: Partial<DeepRequired<T>>): DeepRequired<T>
  (opts: { input?: Partial<DeepNotNull<T>>; notNull: true }): DeepNotNull<T>
  (opts: { input?: Partial<DeepRequired<T>>; notNull?: false }): DeepRequired<T>
}

type DefineInitFn<T> = {
  <O extends Partial<T> & Record<string, any>>(obj?: O): T
}

const defineFull = <T>(
  fields: (notNull: any, input?: any) => DeepRequired<T>,
): DefineFullFn<T> => {
  return (arg?: any): any => {
    const { notNull, input } = arg?.notNull === undefined ? { notNull: false, input: arg } : arg as { notNull: boolean; input?: any }
    if (!input) return fields(notNull)
    return defu(input, fields(notNull, input) as any)
  }
}

const defineInit = <T>(
  fields: (obj?: any) => T,
): DefineInitFn<T> => {
  return <O extends Partial<T> & Record<string, any>>(obj?: O): T => {
    if (!obj) return fields()
    return defu(obj, fields(obj) as any) as T
  }
}

export const $defaultDict_any = (): Types.Dict_any => ({})

export const $defaultDb_store_status = (): Types.Db_store_status => "normal"

export const $defaultDb_sys_user_status = (): Types.Db_sys_user_status => "normal"

export const $fullConfirmIn: DefineFullFn<Types.ConfirmIn> = defineFull<Types.ConfirmIn>(
  (notNull, input) => ({
    key: '',
    original_name: ''
  })
)

export const $initConfirmIn: DefineInitFn<Types.ConfirmIn> = defineInit<Types.ConfirmIn>(
  (input) => ({
    key: '',
    original_name: ''
  })
)

export const $fullConfirmOut: DefineFullFn<Types.ConfirmOut> = defineFull<Types.ConfirmOut>(
  (notNull, input) => ({
    filename: '',
    key: '',
    preview: ''
  })
)

export const $initConfirmOut: DefineInitFn<Types.ConfirmOut> = defineInit<Types.ConfirmOut>(
  (input) => ({
    filename: '',
    key: '',
    preview: ''
  })
)

export const $fullDevSignInReq: DefineFullFn<Types.DevSignInReq> = defineFull<Types.DevSignInReq>(
  (notNull, input) => ({
    username: ''
  })
)

export const $initDevSignInReq: DefineInitFn<Types.DevSignInReq> = defineInit<Types.DevSignInReq>(
  (input) => ({
    username: ''
  })
)

export const $fullIpBanIn: DefineFullFn<Types.IpBanIn> = defineFull<Types.IpBanIn>(
  (notNull, input) => ({
    expires_at: '',
    ip: '',
    reason: ''
  })
)

export const $initIpBanIn: DefineInitFn<Types.IpBanIn> = defineInit<Types.IpBanIn>(
  (input) => ({
    ip: ''
  })
)

export const $fullIpBanUnbanIn: DefineFullFn<Types.IpBanUnbanIn> = defineFull<Types.IpBanUnbanIn>(
  (notNull, input) => ({
    ip: ''
  })
)

export const $initIpBanUnbanIn: DefineInitFn<Types.IpBanUnbanIn> = defineInit<Types.IpBanUnbanIn>(
  (input) => ({
    ip: ''
  })
)

export const $fullSignInBindReq: DefineFullFn<Types.SignInBindReq> = defineFull<Types.SignInBindReq>(
  (notNull, input) => ({
    code: '',
    encrypted: false,
    password: '',
    username: ''
  })
)

export const $initSignInBindReq: DefineInitFn<Types.SignInBindReq> = defineInit<Types.SignInBindReq>(
  (input) => ({
    code: '',
    password: '',
    username: ''
  })
)

export const $fullSignInReq: DefineFullFn<Types.SignInReq> = defineFull<Types.SignInReq>(
  (notNull, input) => ({
    encrypted: false,
    password: '',
    username: ''
  })
)

export const $initSignInReq: DefineInitFn<Types.SignInReq> = defineInit<Types.SignInReq>(
  (input) => ({
    password: '',
    username: ''
  })
)

export const $fullSignInResp: DefineFullFn<Types.SignInResp> = defineFull<Types.SignInResp>(
  (notNull, input) => ({
    expires_in: 0,
    id: 0,
    refresh_token: '',
    token: '',
    token_type: ''
  })
)

export const $initSignInResp: DefineInitFn<Types.SignInResp> = defineInit<Types.SignInResp>(
  (input) => ({
    id: 0,
    token: ''
  })
)

export const $fullStaffWxSignInReq: DefineFullFn<Types.StaffWxSignInReq> = defineFull<Types.StaffWxSignInReq>(
  (notNull, input) => ({
    code: ''
  })
)

export const $initStaffWxSignInReq: DefineInitFn<Types.StaffWxSignInReq> = defineInit<Types.StaffWxSignInReq>(
  (input) => ({
    code: ''
  })
)

export const $fullTicketIn: DefineFullFn<Types.TicketIn> = defineFull<Types.TicketIn>(
  (notNull, input) => ({
    filename: '',
    module: "spu",
    type: "img"
  })
)

export const $initTicketIn: DefineInitFn<Types.TicketIn> = defineInit<Types.TicketIn>(
  (input) => ({
    filename: '',
    module: "spu",
    type: "img"
  })
)

export const $fullTicketOut: DefineFullFn<Types.TicketOut> = defineFull<Types.TicketOut>(
  (notNull, input) => ({
    content_type: '',
    expire: 0,
    key: '',
    url: ''
  })
)

export const $initTicketOut: DefineInitFn<Types.TicketOut> = defineInit<Types.TicketOut>(
  (input) => ({
    content_type: '',
    expire: 0,
    key: '',
    url: ''
  })
)

export const $fullUpdateProfileReq: DefineFullFn<Types.UpdateProfileReq> = defineFull<Types.UpdateProfileReq>(
  (notNull, input) => ({
    avatar_url: '',
    nickname: ''
  })
)

export const $initUpdateProfileReq: DefineInitFn<Types.UpdateProfileReq> = defineInit<Types.UpdateProfileReq>(
  (input) => ({

  })
)

export const $fullDb_media: DefineFullFn<Types.Db_media> = defineFull<Types.Db_media>(
  (notNull, input) => ({
    created_at: '',
    file_size: 0,
    filename: '',
    id: 0,
    mime_type: '',
    module: '',
    object_key: '',
    original_name: '',
    preview: '',
    updated_at: ''
  })
)

export const $initDb_media: DefineInitFn<Types.Db_media> = defineInit<Types.Db_media>(
  (input) => ({

  })
)

export const $fullDb_system_config: DefineFullFn<Types.Db_system_config> = defineFull<Types.Db_system_config>(
  (notNull, input) => ({
    config_key: '',
    config_value: '',
    created_at: '',
    id: 0,
    note: '',
    updated_at: ''
  })
)

export const $initDb_system_config: DefineInitFn<Types.Db_system_config> = defineInit<Types.Db_system_config>(
  (input) => ({

  })
)

export const $fullOrms_page_db_media: DefineFullFn<Types.Orms_page_db_media> = defineFull<Types.Orms_page_db_media>(
  (notNull, input) => ({
    content: [],
    page: 0,
    total: 0
  })
)

export const $initOrms_page_db_media: DefineInitFn<Types.Orms_page_db_media> = defineInit<Types.Orms_page_db_media>(
  (input) => ({

  })
)

export const $fullOrms_page_root_admin_out: DefineFullFn<Types.Orms_page_root_admin_out> = defineFull<Types.Orms_page_root_admin_out>(
  (notNull, input) => ({
    content: [],
    page: 0,
    total: 0
  })
)

export const $initOrms_page_root_admin_out: DefineInitFn<Types.Orms_page_root_admin_out> = defineInit<Types.Orms_page_root_admin_out>(
  (input) => ({

  })
)

export const $fullOrms_page_root_ip_ban_out: DefineFullFn<Types.Orms_page_root_ip_ban_out> = defineFull<Types.Orms_page_root_ip_ban_out>(
  (notNull, input) => ({
    content: [],
    page: 0,
    total: 0
  })
)

export const $initOrms_page_root_ip_ban_out: DefineInitFn<Types.Orms_page_root_ip_ban_out> = defineInit<Types.Orms_page_root_ip_ban_out>(
  (input) => ({

  })
)

export const $fullRoot_admin_in: DefineFullFn<Types.Root_admin_in> = defineFull<Types.Root_admin_in>(
  (notNull, input) => ({
    name: '',
    password: '',
    phone: '',
    remark: '',
    roles: [],
    status: $defaultDb_sys_user_status(),
    store_ids: [],
    supplier_id: 0,
    username: '',
    wx_openid: ''
  })
)

export const $initRoot_admin_in: DefineInitFn<Types.Root_admin_in> = defineInit<Types.Root_admin_in>(
  (input) => ({
    username: ''
  })
)

export const $fullRoot_admin_out: DefineFullFn<Types.Root_admin_out> = defineFull<Types.Root_admin_out>(
  (notNull, input) => ({
    created_at: '',
    id: 0,
    last_ip: '',
    last_login: 0,
    name: '',
    phone: '',
    remark: '',
    roles: [],
    status: $defaultDb_sys_user_status(),
    store_ids: [],
    supplier_id: 0,
    updated_at: '',
    username: '',
    wx_openid: ''
  })
)

export const $initRoot_admin_out: DefineInitFn<Types.Root_admin_out> = defineInit<Types.Root_admin_out>(
  (input) => ({
    created_at: '',
    id: 0,
    last_ip: '',
    last_login: 0,
    name: '',
    phone: '',
    remark: '',
    status: $defaultDb_sys_user_status(),
    updated_at: '',
    username: ''
  })
)

export const $fullRoot_auth_me_admin_out: DefineFullFn<Types.Root_auth_me_admin_out> = defineFull<Types.Root_auth_me_admin_out>(
  (notNull, input) => ({
    avatar_url: '',
    id: 0,
    last_ip: '',
    last_login: 0,
    name: '',
    phone: '',
    remark: '',
    roles: [],
    status: $defaultDb_sys_user_status(),
    store_id: 0,
    store_ids: [],
    stores: [],
    username: '',
    wx_nickname: ''
  })
)

export const $initRoot_auth_me_admin_out: DefineInitFn<Types.Root_auth_me_admin_out> = defineInit<Types.Root_auth_me_admin_out>(
  (input) => ({
    id: 0,
    last_ip: '',
    last_login: 0,
    name: '',
    phone: '',
    remark: '',
    roles: [],
    status: $defaultDb_sys_user_status(),
    username: ''
  })
)

export const $fullRoot_ip_ban_out: DefineFullFn<Types.Root_ip_ban_out> = defineFull<Types.Root_ip_ban_out>(
  (notNull, input) => ({
    created_at: '',
    created_by: 0,
    created_by_name: '',
    expires_at: '',
    id: 0,
    ip: '',
    reason: '',
    status: ''
  })
)

export const $initRoot_ip_ban_out: DefineInitFn<Types.Root_ip_ban_out> = defineInit<Types.Root_ip_ban_out>(
  (input) => ({

  })
)

export const $fullRoot_logout_req: DefineFullFn<Types.Root_logout_req> = defineFull<Types.Root_logout_req>(
  (notNull, input) => ({
    refresh_token: ''
  })
)

export const $initRoot_logout_req: DefineInitFn<Types.Root_logout_req> = defineInit<Types.Root_logout_req>(
  (input) => ({

  })
)

export const $fullRoot_permission_out: DefineFullFn<Types.Root_permission_out> = defineFull<Types.Root_permission_out>(
  (notNull, input) => ({
    created_at: '',
    description: '',
    group: '',
    id: 0,
    name: '',
    slug: '',
    updated_at: ''
  })
)

export const $initRoot_permission_out: DefineInitFn<Types.Root_permission_out> = defineInit<Types.Root_permission_out>(
  (input) => ({
    created_at: '',
    description: '',
    group: '',
    id: 0,
    name: '',
    slug: '',
    updated_at: ''
  })
)

export const $fullRoot_refresh_token_req: DefineFullFn<Types.Root_refresh_token_req> = defineFull<Types.Root_refresh_token_req>(
  (notNull, input) => ({
    refresh_token: '',
    user_id: 0
  })
)

export const $initRoot_refresh_token_req: DefineInitFn<Types.Root_refresh_token_req> = defineInit<Types.Root_refresh_token_req>(
  (input) => ({
    refresh_token: '',
    user_id: 0
  })
)

export const $fullRoot_role_in: DefineFullFn<Types.Root_role_in> = defineFull<Types.Root_role_in>(
  (notNull, input) => ({
    description: '',
    name: '',
    permissions: [],
    slug: ''
  })
)

export const $initRoot_role_in: DefineInitFn<Types.Root_role_in> = defineInit<Types.Root_role_in>(
  (input) => ({
    name: '',
    slug: ''
  })
)

export const $fullRoot_role_out: DefineFullFn<Types.Root_role_out> = defineFull<Types.Root_role_out>(
  (notNull, input) => ({
    created_at: '',
    description: '',
    id: 0,
    is_system: false,
    name: '',
    permissions: [],
    slug: '',
    updated_at: ''
  })
)

export const $initRoot_role_out: DefineInitFn<Types.Root_role_out> = defineInit<Types.Root_role_out>(
  (input) => ({
    created_at: '',
    description: '',
    id: 0,
    is_system: false,
    name: '',
    slug: '',
    updated_at: ''
  })
)

export const $fullRoot_store_brief_out: DefineFullFn<Types.Root_store_brief_out> = defineFull<Types.Root_store_brief_out>(
  (notNull, input) => ({
    id: 0,
    name: ''
  })
)

export const $initRoot_store_brief_out: DefineInitFn<Types.Root_store_brief_out> = defineInit<Types.Root_store_brief_out>(
  (input) => ({

  })
)

export const $fullRoot_store_in: DefineFullFn<Types.Root_store_in> = defineFull<Types.Root_store_in>(
  (notNull, input) => ({
    address: '',
    attatch: $defaultDict_any(),
    code: '',
    name: '',
    phone: '',
    status: $defaultDb_store_status()
  })
)

export const $initRoot_store_in: DefineInitFn<Types.Root_store_in> = defineInit<Types.Root_store_in>(
  (input) => ({
    code: '',
    name: '',
    status: $defaultDb_store_status()
  })
)

export const $fullRoot_store_out: DefineFullFn<Types.Root_store_out> = defineFull<Types.Root_store_out>(
  (notNull, input) => ({
    address: '',
    attatch: $defaultDict_any(),
    code: '',
    created_at: '',
    id: 0,
    name: '',
    phone: '',
    status: $defaultDb_store_status(),
    updated_at: ''
  })
)

export const $initRoot_store_out: DefineInitFn<Types.Root_store_out> = defineInit<Types.Root_store_out>(
  (input) => ({
    address: '',
    code: '',
    created_at: '',
    id: 0,
    name: '',
    phone: '',
    status: $defaultDb_store_status(),
    updated_at: ''
  })
)

export const $fullRoot_store_status_in: DefineFullFn<Types.Root_store_status_in> = defineFull<Types.Root_store_status_in>(
  (notNull, input) => ({
    status: $defaultDb_store_status()
  })
)

export const $initRoot_store_status_in: DefineInitFn<Types.Root_store_status_in> = defineInit<Types.Root_store_status_in>(
  (input) => ({
    status: $defaultDb_store_status()
  })
)

export const $fullRoot_system_config_in: DefineFullFn<Types.Root_system_config_in> = defineFull<Types.Root_system_config_in>(
  (notNull, input) => ({
    key: '',
    note: '',
    value: ''
  })
)

export const $initRoot_system_config_in: DefineInitFn<Types.Root_system_config_in> = defineInit<Types.Root_system_config_in>(
  (input) => ({
    key: '',
    value: ''
  })
)
