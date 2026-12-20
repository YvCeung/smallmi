let token = ''
let refreshing
const prefix = '/api/v1/'
const lock = fn => navigator.locks ? navigator.locks.request('smallmi-login', fn) : fn()

async function request(path, body, space, bearer, signal) {
  const headers = {}
  if (bearer) headers.Authorization = 'Bearer ' + bearer
  if (space) headers['X-Workspace-ID'] = space
  if (body) headers['Content-Type'] = 'application/json'
  const response = await fetch(prefix + path, {
    method: body ? 'POST' : 'GET', headers, body: JSON.stringify(body), signal
  })
  const data = await response.json().catch(() => ({}))
  if (!response.ok) throw Object.assign(new Error(data.error || '请求失败，请稍后重试'), { status: response.status })
  return data
}

export async function login(input, register) {
  if (register) await request('auth/register', input)
  await lock(async () => { token = (await request('auth/login', input)).accessToken })
}

export async function logout() {
  await lock(async () => {
    await request('auth/logout', {})
    token = ''
  })
}

// 多个标签页串行刷新，避免重用旧 Cookie。
export function refresh() {
  if (!refreshing) {
    refreshing = lock(async () => {
      token = (await request('auth/refresh', {})).accessToken
    }).finally(() => { refreshing = null })
  }
  return refreshing
}

export async function api(path, body, space, signal) {
  const sent = token
  try {
    return await request(path, body, space, sent, signal)
  } catch (err) {
    if (err.status !== 401) throw err
    if (token === sent) await refresh()
    return request(path, body, space, token, signal)
  }
}
