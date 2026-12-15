import { clsx, type ClassValue } from 'clsx'
import { twMerge } from 'tailwind-merge'

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs))
}

export function shortHash(h: string | undefined | null, n = 10) {
  if (!h) return ''
  return h.slice(0, n)
}

export function randomKey() {
  return crypto.randomUUID()
}
