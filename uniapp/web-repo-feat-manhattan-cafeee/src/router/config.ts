export const PP = {
  login: '/pages/login/index' as const,
  staff: {
    index: '/pages/staff/index' as const,
    profile: '/pages/staff/profile' as const,
  },
} as const

export const LoginPath = PP.login

export const TAB_PATHS: string[] = [
  PP.staff.index,
  PP.staff.profile,
]
