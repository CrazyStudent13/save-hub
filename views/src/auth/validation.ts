export const EMAIL_RE = /^[A-Za-z0-9._%+-]+@([A-Za-z0-9-]+\.)+[A-Za-z]{2,}$/
export const EMAIL_CODE_RE = /^\d{6}$/
export const PASSWORD_HINT = '6-20 位，需包含数字、字母、特殊字符中的至少两类'

const PASSWORD_KIND_RES = [/\d/, /[a-zA-Z]/, /[^a-zA-Z0-9]/]

function countPasswordKinds(password: string): number {
  return PASSWORD_KIND_RES.filter((re) => re.test(password)).length
}

export function isPasswordComplexEnough(password: string): boolean {
  return countPasswordKinds(password) >= 2
}

export function passwordStrength(password: string): number {
  return !password || password.length < 6 ? 0 : countPasswordKinds(password)
}

export function cleanEmail(value: string): string {
  return value.replace(/[^A-Za-z0-9._%+-@]/g, '')
}

export function stripSpaces(value: string): string {
  return value.replace(/\s/g, '')
}

export function stripNonDigits(value: string): string {
  return value.replace(/\D/g, '')
}
