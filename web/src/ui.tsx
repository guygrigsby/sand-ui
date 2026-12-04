import { useState } from 'react'
import { act } from './api'

export function Arabic({ children }: { children: string }) {
  return <span className="ar" lang="ar" dir="rtl" aria-hidden="true">{children}</span>
}

// Star is the eight-pointed khatam: two squares, one turned an eighth.
export function Star({ className = 'star' }: { className?: string }) {
  return (
    <svg className={className} viewBox="0 0 40 40" aria-hidden="true">
      <g fill="none" stroke="currentColor" strokeWidth="2">
        <rect x="9" y="9" width="22" height="22" />
        <rect x="9" y="9" width="22" height="22" transform="rotate(45 20 20)" />
        <circle cx="20" cy="20" r="5" fill="currentColor" fillOpacity="0.25" />
      </g>
    </svg>
  )
}

// Pyramid is one of Giza's three: a shaded face and a face the low sun lights, split at the ridge
// it shows the viewer, the ridge picked out in a hairline of light.
function Pyramid({ x, w, h, base, lit, shade }: { x: number; w: number; h: number; base: number; lit: string; shade: string }) {
  const apex = `${x},${base - h}`, left = `${x - w / 2},${base}`, right = `${x + w / 2},${base}`, ridge = `${x + w * 0.12},${base}`
  return (
    <g>
      <polygon points={`${left} ${apex} ${ridge}`} fill={shade} />
      <polygon points={`${ridge} ${apex} ${right}`} fill={lit} />
      <line x1={x} y1={base - h} x2={x + w * 0.12} y2={base} stroke="#d9c4a0" strokeOpacity="0.25" strokeWidth="1" />
    </g>
  )
}

// Sky is dusk over the dunes and the pyramids, behind the page. The far pyramid is the haziest.
export function Sky() {
  return (
    <div className="sky" aria-hidden="true">
      <div className="sun" />
      <svg viewBox="0 0 1440 320" preserveAspectRatio="xMidYMax slice">
        <path fill="#4b403f" d="M0 165 C 200 130 360 135 520 150 S 860 125 1040 140 S 1320 120 1440 135 V320 H0Z" />
        <Pyramid x={1010} w={190} h={98} base={204} lit="#6a5a4f" shade="#37302f" />
        <Pyramid x={850} w={250} h={128} base={210} lit="#7a6550" shade="#3a3130" />
        <Pyramid x={640} w={118} h={60} base={210} lit="#6f5d4f" shade="#383030" />
        <path fill="#3a3135" d="M0 222 C 220 188 420 208 640 206 S 1000 184 1180 200 S 1380 206 1440 198 V320 H0Z" />
        <path fill="#25212a" d="M0 270 C 260 236 520 252 760 262 S 1180 234 1440 250 V320 H0Z" />
      </svg>
    </div>
  )
}

// Command is a command to type somewhere else, with a button that copies it.
export function Command({ text, where }: { text: string; where?: string }) {
  const [copied, setCopied] = useState(false)
  const copy = async () => {
    await navigator.clipboard.writeText(text)
    setCopied(true)
    setTimeout(() => setCopied(false), 1500)
  }
  return (
    <span className="command">
      {where && <span className="where">{where}</span>}
      <code>{text}</code>
      <button type="button" className="quiet" onClick={copy} aria-label={`Copy ${text}`}>{copied ? 'Copied' : 'Copy'}</button>
    </span>
  )
}

// RemoveTicket takes one ticket out of a waiting inbox file, after asking once.
export function RemoveTicket({ owner, repo, file, ticket }: { owner: string; repo: string; file: string; ticket: string }) {
  const [asking, setAsking] = useState(false)
  const [error, setError] = useState('')
  const remove = async () => {
    const why = await act(`/api/inbox/${owner}/${repo}/${encodeURIComponent(file)}/remove?key=${encodeURIComponent(ticket)}`)
    if (why) setError(why); else setAsking(false)
  }
  if (error) return <span className="error"> {error}</span>
  if (!asking) return <button type="button" className="quiet small" onClick={() => setAsking(true)} aria-label={`Remove ${ticket} from the inbox`}>Remove</button>
  return (
    <span className="confirm">
      Remove {ticket}?
      <button type="button" className="quiet small danger" onClick={remove}>Remove</button>
      <button type="button" className="quiet small" onClick={() => setAsking(false)}>Keep</button>
    </span>
  )
}
