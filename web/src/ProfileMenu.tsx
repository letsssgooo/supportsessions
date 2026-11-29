import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'
import type { User } from './api'

export const roleLabels = { employee: 'Сотрудник', engineer: 'Инженер' }

type Props = {
  profile: User
  profiles: User[]
  disabled: boolean
  onButtonReady: (button: HTMLButtonElement | null) => void
  onSelect: (id: string) => void
}

export function ProfileMenu({ profile, profiles, disabled, onButtonReady, onSelect }: Props) {
  const [open, setOpen] = useState(false)
  const menuId = useId()
  const control = useRef<HTMLDivElement>(null)
  const menu = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) return
    menu.current?.querySelector<HTMLButtonElement>('[aria-checked="true"]')?.focus()

    function dismissOutside(event: PointerEvent) {
      if (!control.current?.contains(event.target as Node)) setOpen(false)
    }

    document.addEventListener('pointerdown', dismissOutside)
    return () => document.removeEventListener('pointerdown', dismissOutside)
  }, [open])

  function closeAndFocusButton() {
    setOpen(false)
    control.current?.querySelector('button')?.focus()
  }

  function navigateMenu(event: KeyboardEvent<HTMLDivElement>) {
    if (event.key === 'Escape' || event.key === 'Tab') {
      if (event.key === 'Escape') event.preventDefault()
      closeAndFocusButton()
      return
    }
    if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return
    event.preventDefault()
    const options = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>('[role="menuitemradio"]'))
    const current = options.findIndex((option) => option === document.activeElement)
    let next = 0
    if (event.key === 'End') next = options.length - 1
    if (event.key === 'ArrowDown') next = (current + 1) % options.length
    if (event.key === 'ArrowUp') next = (current - 1 + options.length) % options.length
    options[next]?.focus()
  }

  return (
    <div className="profile-control" ref={control} onBlur={(event) => {
      if (!event.currentTarget.contains(event.relatedTarget)) setOpen(false)
    }}>
      <button
        type="button"
        className="profile-trigger"
        ref={onButtonReady}
        disabled={disabled}
        aria-label={`Учебный профиль: ${profile.name}`}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={open ? menuId : undefined}
        onClick={() => setOpen(!open)}
        onKeyDown={(event) => {
          if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
            event.preventDefault()
            setOpen(true)
          }
        }}
      >
        <span className="avatar" aria-hidden="true">{profile.name[0]}</span>
        <span className="profile-text">
          <strong>{profile.name}</strong>
          <small className="profile-meta">{roleLabels[profile.role]} · {profile.department}</small>
        </span>
        <span className="profile-chevron" aria-hidden="true" />
      </button>
      {open && (
        <div className="profile-menu" id={menuId} ref={menu} role="menu" aria-label="Учебные профили" onKeyDown={navigateMenu}>
          {profiles.map((option) => {
            const selected = option.id === profile.id
            return (
              <button
                key={option.id}
                type="button"
                className="profile-menu-item"
                role="menuitemradio"
                aria-checked={selected}
                tabIndex={-1}
                onClick={() => {
                  closeAndFocusButton()
                  if (!selected) onSelect(option.id)
                }}
              >
                <span className="avatar" aria-hidden="true">{option.name[0]}</span>
                <span className="profile-text">
                  <strong>{option.name}</strong>
                  <small className="profile-meta">{roleLabels[option.role]} · {option.department}</small>
                </span>
                {selected && <span className="profile-check" aria-hidden="true" />}
              </button>
            )
          })}
        </div>
      )}
    </div>
  )
}
