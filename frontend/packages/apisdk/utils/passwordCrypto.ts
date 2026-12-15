import { alovaInstance } from '../lib/api'

function pemToDer(pem: string): Uint8Array<ArrayBuffer> {
  const lines = pem.split('\n')
  const base64 = lines
    .filter((line) => !line.startsWith('-----'))
    .join('')
    .trim()
  const binary = atob(base64)
  const bytes = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i++) {
    bytes[i] = binary.charCodeAt(i)
  }
  return bytes
}

export async function encryptPassword(publicKeyPem: string, password: string): Promise<string> {
  const der = pemToDer(publicKeyPem)
  const key = await crypto.subtle.importKey('spki', der, { name: 'RSA-OAEP', hash: 'SHA-256' }, false, ['encrypt'])
  const encoded = new TextEncoder().encode(password)
  const encrypted = await crypto.subtle.encrypt({ name: 'RSA-OAEP' }, key, encoded)
  return btoa(String.fromCharCode(...new Uint8Array(encrypted)))
}

let cachedPubKey: string | null = null

export async function fetchPublicKey(): Promise<string> {
  if (cachedPubKey) {
    return cachedPubKey
  }
  const baseURL = alovaInstance.options.baseURL || ''
  const resp = await fetch(`${baseURL}/root/api/v1/auth/password-pubkey`)
  if (!resp.ok) {
    throw new Error(`Failed to fetch public key: ${resp.status}`)
  }
  const data = await resp.json()
  const key: string = data.key
  cachedPubKey = key
  return key
}
