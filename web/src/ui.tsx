import { useState } from 'react'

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

// Sky is dusk over the dunes, behind the page.
export function Sky() {
  return (
    <div className="sky" aria-hidden="true">
      <div className="sun" />
      <svg viewBox="0 0 1440 320" preserveAspectRatio="none">
        <path fill="#6b3a35" d="M0 170 C 180 110 320 120 480 160 S 820 120 980 140 S 1300 100 1440 130 V320 H0Z" />
        <path fill="#4a2730" d="M0 220 C 220 160 400 200 620 210 S 980 150 1160 190 S 1380 200 1440 185 V320 H0Z" />
        <path fill="#2a1726" d="M0 270 C 260 230 520 250 760 262 S 1180 230 1440 250 V320 H0Z" />
        <g fill="#1a0f1c">
          <path d="M1060 205 l14 -46 l14 46 Z" /><path d="M1098 205 l10 -32 l10 32 Z" />
          <rect x="1180" y="160" width="3" height="46" /><circle cx="1181.5" cy="156" r="5" />
          <path d="M1166 206 h31 v-30 a15.5 15.5 0 0 0 -31 0 Z" />
        </g>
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
