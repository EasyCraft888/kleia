/** Wails sends bytes as base64: the bytes of `data` as base64. */
export function toBase64(data: Uint8Array): string {
  let binary = ''
  const chunk = 0x8000
  for (let index = 0; index < data.length; index += chunk) {
    binary += String.fromCharCode(...data.subarray(index, index + chunk))
  }
  return btoa(binary)
}

/** The bytes of a base64 text from Wails; null or empty: no byte. */
export function fromBase64(text: string | null): Uint8Array {
  const binary = atob(text ?? '')
  const bytes = new Uint8Array(binary.length)
  for (let index = 0; index < binary.length; index++) {
    bytes[index] = binary.charCodeAt(index)
  }
  return bytes
}
