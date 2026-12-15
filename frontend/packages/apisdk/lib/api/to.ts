/* eslint-disable @typescript-eslint/no-explicit-any */
import * as defaults from './defaults'
import type Types from './globals'
import { deepFill } from '@ws-hmeqo/util/lib'

type DefineToFn<T> = {
  (obj: any): T
  <O extends object>(obj: any, fnOverride: (obj?: any) => O): O
}

const defineTo = <T extends object>(
  toFn: (obj: any) => Partial<T>,
  pkFn: (obj: any) => Partial<T>,
  fn: (obj?: any) => T,
): DefineToFn<T> => {
  return <O extends object>(obj: any, fnOverride?: (obj?: any) => O): T | O => {
    const result: Partial<T> = obj != null ? toFn(obj) : {}

    if (obj != null) {
      for (const [k, v] of Object.entries(pkFn(obj))) {
        if (v !== undefined) result[k as keyof T] = v as T[keyof T]
      }
    }

    const source = (fnOverride ?? fn)(result);
    deepFill(result, source);

    return result as T | O;
  }
}

export const $toConfirmIn: DefineToFn<Types.ConfirmIn> = defineTo<Types.ConfirmIn>(
  (obj) => ({
    key: obj?.key,
    original_name: obj?.original_name
  }),
  (obj) => ({}),
  defaults.$initConfirmIn
)

export const $toConfirmOut: DefineToFn<Types.ConfirmOut> = defineTo<Types.ConfirmOut>(
  (obj) => ({
    filename: obj?.filename,
    key: obj?.key,
    preview: obj?.preview
  }),
  (obj) => ({}),
  defaults.$initConfirmOut
)

export const $toDevSignInReq: DefineToFn<Types.DevSignInReq> = defineTo<Types.DevSignInReq>(
  (obj) => ({
    username: obj?.username
  }),
  (obj) => ({}),
  defaults.$initDevSignInReq
)

export const $toIpBanIn: DefineToFn<Types.IpBanIn> = defineTo<Types.IpBanIn>(
  (obj) => ({
    expires_at: obj?.expires_at,
    ip: obj?.ip,
    reason: obj?.reason
  }),
  (obj) => ({}),
  defaults.$initIpBanIn
)

export const $toIpBanUnbanIn: DefineToFn<Types.IpBanUnbanIn> = defineTo<Types.IpBanUnbanIn>(
  (obj) => ({
    ip: obj?.ip
  }),
  (obj) => ({}),
  defaults.$initIpBanUnbanIn
)

export const $toSignInBindReq: DefineToFn<Types.SignInBindReq> = defineTo<Types.SignInBindReq>(
  (obj) => ({
    code: obj?.code,
    encrypted: obj?.encrypted,
    password: obj?.password,
    username: obj?.username
  }),
  (obj) => ({}),
  defaults.$initSignInBindReq
)

export const $toSignInReq: DefineToFn<Types.SignInReq> = defineTo<Types.SignInReq>(
  (obj) => ({
    encrypted: obj?.encrypted,
    password: obj?.password,
    username: obj?.username
  }),
  (obj) => ({}),
  defaults.$initSignInReq
)

export const $toSignInResp: DefineToFn<Types.SignInResp> = defineTo<Types.SignInResp>(
  (obj) => ({
    expires_in: obj?.expires_in,
    id: obj?.id,
    refresh_token: obj?.refresh_token,
    token: obj?.token,
    token_type: obj?.token_type
  }),
  (obj) => ({}),
  defaults.$initSignInResp
)

export const $toStaffWxSignInReq: DefineToFn<Types.StaffWxSignInReq> = defineTo<Types.StaffWxSignInReq>(
  (obj) => ({
    code: obj?.code
  }),
  (obj) => ({}),
  defaults.$initStaffWxSignInReq
)

export const $toTicketIn: DefineToFn<Types.TicketIn> = defineTo<Types.TicketIn>(
  (obj) => ({
    filename: obj?.filename,
    module: obj?.module,
    type: obj?.type
  }),
  (obj) => ({}),
  defaults.$initTicketIn
)

export const $toTicketOut: DefineToFn<Types.TicketOut> = defineTo<Types.TicketOut>(
  (obj) => ({
    content_type: obj?.content_type,
    expire: obj?.expire,
    key: obj?.key,
    url: obj?.url
  }),
  (obj) => ({}),
  defaults.$initTicketOut
)

export const $toUpdateProfileReq: DefineToFn<Types.UpdateProfileReq> = defineTo<Types.UpdateProfileReq>(
  (obj) => ({
    avatar_url: obj?.avatar_url,
    nickname: obj?.nickname
  }),
  (obj) => ({}),
  defaults.$initUpdateProfileReq
)

export const $toDb_media: DefineToFn<Types.Db_media> = defineTo<Types.Db_media>(
  (obj) => ({
    created_at: obj?.created_at,
    file_size: obj?.file_size,
    filename: obj?.filename,
    id: obj?.id,
    mime_type: obj?.mime_type,
    module: obj?.module,
    object_key: obj?.object_key,
    original_name: obj?.original_name,
    preview: obj?.preview,
    updated_at: obj?.updated_at
  }),
  (obj) => ({}),
  defaults.$initDb_media
)

export const $toDb_system_config: DefineToFn<Types.Db_system_config> = defineTo<Types.Db_system_config>(
  (obj) => ({
    config_key: obj?.config_key,
    config_value: obj?.config_value,
    created_at: obj?.created_at,
    id: obj?.id,
    note: obj?.note,
    updated_at: obj?.updated_at
  }),
  (obj) => ({}),
  defaults.$initDb_system_config
)

export const $toOrms_page_db_media: DefineToFn<Types.Orms_page_db_media> = defineTo<Types.Orms_page_db_media>(
  (obj) => ({
    content: obj?.content?.map((i: any) => $toDb_media(i)),
    page: obj?.page,
    total: obj?.total
  }),
  (obj) => ({}),
  defaults.$initOrms_page_db_media
)

export const $toOrms_page_root_admin_out: DefineToFn<Types.Orms_page_root_admin_out> = defineTo<Types.Orms_page_root_admin_out>(
  (obj) => ({
    content: obj?.content?.map((i: any) => $toRoot_admin_out(i)),
    page: obj?.page,
    total: obj?.total
  }),
  (obj) => ({}),
  defaults.$initOrms_page_root_admin_out
)

export const $toOrms_page_root_ip_ban_out: DefineToFn<Types.Orms_page_root_ip_ban_out> = defineTo<Types.Orms_page_root_ip_ban_out>(
  (obj) => ({
    content: obj?.content?.map((i: any) => $toRoot_ip_ban_out(i)),
    page: obj?.page,
    total: obj?.total
  }),
  (obj) => ({}),
  defaults.$initOrms_page_root_ip_ban_out
)

export const $toRoot_admin_in: DefineToFn<Types.Root_admin_in> = defineTo<Types.Root_admin_in>(
  (obj) => ({
    name: obj?.name,
    password: obj?.password,
    phone: obj?.phone,
    remark: obj?.remark,
    roles: obj?.roles,
    status: obj?.status,
    store_ids: obj?.store_ids,
    supplier_id: obj?.supplier_id,
    username: obj?.username,
    wx_openid: obj?.wx_openid
  }),
  (obj) => ({ store_ids: obj?.store?.map((i: any) => i?.id), supplier_id: obj?.supplier?.id }),
  defaults.$initRoot_admin_in
)

export const $toRoot_admin_out: DefineToFn<Types.Root_admin_out> = defineTo<Types.Root_admin_out>(
  (obj) => ({
    created_at: obj?.created_at,
    id: obj?.id,
    last_ip: obj?.last_ip,
    last_login: obj?.last_login,
    name: obj?.name,
    phone: obj?.phone,
    remark: obj?.remark,
    roles: obj?.roles?.map((i: any) => $toRoot_role_out(i)),
    status: obj?.status,
    store_ids: obj?.store_ids,
    supplier_id: obj?.supplier_id,
    updated_at: obj?.updated_at,
    username: obj?.username,
    wx_openid: obj?.wx_openid
  }),
  (obj) => ({ store_ids: obj?.store?.map((i: any) => i?.id), supplier_id: obj?.supplier?.id }),
  defaults.$initRoot_admin_out
)

export const $toRoot_auth_me_admin_out: DefineToFn<Types.Root_auth_me_admin_out> = defineTo<Types.Root_auth_me_admin_out>(
  (obj) => ({
    avatar_url: obj?.avatar_url,
    id: obj?.id,
    last_ip: obj?.last_ip,
    last_login: obj?.last_login,
    name: obj?.name,
    phone: obj?.phone,
    remark: obj?.remark,
    roles: obj?.roles?.map((i: any) => $toRoot_role_out(i)),
    status: obj?.status,
    store_id: obj?.store_id,
    store_ids: obj?.store_ids,
    stores: obj?.stores?.map((i: any) => $toRoot_store_brief_out(i)),
    username: obj?.username,
    wx_nickname: obj?.wx_nickname
  }),
  (obj) => ({ store_id: obj?.store?.id, store_ids: obj?.store?.map((i: any) => i?.id) }),
  defaults.$initRoot_auth_me_admin_out
)

export const $toRoot_ip_ban_out: DefineToFn<Types.Root_ip_ban_out> = defineTo<Types.Root_ip_ban_out>(
  (obj) => ({
    created_at: obj?.created_at,
    created_by: obj?.created_by,
    created_by_name: obj?.created_by_name,
    expires_at: obj?.expires_at,
    id: obj?.id,
    ip: obj?.ip,
    reason: obj?.reason,
    status: obj?.status
  }),
  (obj) => ({}),
  defaults.$initRoot_ip_ban_out
)

export const $toRoot_logout_req: DefineToFn<Types.Root_logout_req> = defineTo<Types.Root_logout_req>(
  (obj) => ({
    refresh_token: obj?.refresh_token
  }),
  (obj) => ({}),
  defaults.$initRoot_logout_req
)

export const $toRoot_permission_out: DefineToFn<Types.Root_permission_out> = defineTo<Types.Root_permission_out>(
  (obj) => ({
    created_at: obj?.created_at,
    description: obj?.description,
    group: obj?.group,
    id: obj?.id,
    name: obj?.name,
    slug: obj?.slug,
    updated_at: obj?.updated_at
  }),
  (obj) => ({}),
  defaults.$initRoot_permission_out
)

export const $toRoot_refresh_token_req: DefineToFn<Types.Root_refresh_token_req> = defineTo<Types.Root_refresh_token_req>(
  (obj) => ({
    refresh_token: obj?.refresh_token,
    user_id: obj?.user_id
  }),
  (obj) => ({ user_id: obj?.user?.id }),
  defaults.$initRoot_refresh_token_req
)

export const $toRoot_role_in: DefineToFn<Types.Root_role_in> = defineTo<Types.Root_role_in>(
  (obj) => ({
    description: obj?.description,
    name: obj?.name,
    permissions: obj?.permissions,
    slug: obj?.slug
  }),
  (obj) => ({}),
  defaults.$initRoot_role_in
)

export const $toRoot_role_out: DefineToFn<Types.Root_role_out> = defineTo<Types.Root_role_out>(
  (obj) => ({
    created_at: obj?.created_at,
    description: obj?.description,
    id: obj?.id,
    is_system: obj?.is_system,
    name: obj?.name,
    permissions: obj?.permissions?.map((i: any) => $toRoot_permission_out(i)),
    slug: obj?.slug,
    updated_at: obj?.updated_at
  }),
  (obj) => ({}),
  defaults.$initRoot_role_out
)

export const $toRoot_store_brief_out: DefineToFn<Types.Root_store_brief_out> = defineTo<Types.Root_store_brief_out>(
  (obj) => ({
    id: obj?.id,
    name: obj?.name
  }),
  (obj) => ({}),
  defaults.$initRoot_store_brief_out
)

export const $toRoot_store_in: DefineToFn<Types.Root_store_in> = defineTo<Types.Root_store_in>(
  (obj) => ({
    address: obj?.address,
    attatch: obj?.attatch,
    code: obj?.code,
    name: obj?.name,
    phone: obj?.phone,
    status: obj?.status
  }),
  (obj) => ({}),
  defaults.$initRoot_store_in
)

export const $toRoot_store_out: DefineToFn<Types.Root_store_out> = defineTo<Types.Root_store_out>(
  (obj) => ({
    address: obj?.address,
    attatch: obj?.attatch,
    code: obj?.code,
    created_at: obj?.created_at,
    id: obj?.id,
    name: obj?.name,
    phone: obj?.phone,
    status: obj?.status,
    updated_at: obj?.updated_at
  }),
  (obj) => ({}),
  defaults.$initRoot_store_out
)

export const $toRoot_store_status_in: DefineToFn<Types.Root_store_status_in> = defineTo<Types.Root_store_status_in>(
  (obj) => ({
    status: obj?.status
  }),
  (obj) => ({}),
  defaults.$initRoot_store_status_in
)

export const $toRoot_system_config_in: DefineToFn<Types.Root_system_config_in> = defineTo<Types.Root_system_config_in>(
  (obj) => ({
    key: obj?.key,
    note: obj?.note,
    value: obj?.value
  }),
  (obj) => ({}),
  defaults.$initRoot_system_config_in
)
