// act posts an action and returns the server's refusal in its own words, or null when it worked.
export async function act(url: string, body = ''): Promise<string | null> {
  const res = await fetch(url, { method: 'POST', body })
  return res.ok ? null : (await res.text()).trim()
}
