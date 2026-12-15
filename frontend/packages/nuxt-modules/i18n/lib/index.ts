/**
 * @description Fill in missing i18n locale records based on a reference record.
 * @example
 * fillI18nLocaleRecords({ 'hello': 'Hello' }, { 'hello': 'Hola', 'welcome': 'Bienvenido' })
 * => { 'hello': 'Hello', 'welcome': 'Welcome' }
 */
export function fillI18nLocaleRecords(
  current: Record<string, string>,
  reference?: Record<string, string>,
): Record<string, string> {
  const result: Record<string, string> = { ...current }
  for (const key in reference || current) {
    if (result?.[key] === undefined) {
      const parts = key.split('$')
      const lastPart = parts[parts.length - 1] || ''
      result[key] = lastPart.charAt(0).toUpperCase() + lastPart.slice(1)
    }
  }
  return result
}
