import { useCallback, useEffect, useRef, useState, type MouseEvent } from 'react'
import { api, ApiError, errorMessage, type Ticket, type TicketInput, type TicketSummary, type User } from './api'
import { EngineerDesk } from './EngineerDesk'
import { TicketCard } from './TicketCard'
import { TicketList, ticketPath } from './TicketList'
import { TicketForm } from './TicketForm'
import { ProfileMenu, roleLabels } from './ProfileMenu'

const profiles: User[] = [
  { id: 'user_1', name: 'Анна', role: 'employee', department: 'Бухгалтерия' },
  { id: 'user_2', name: 'Дмитрий', role: 'employee', department: 'Маркетинг' },
  { id: 'eng_1', name: 'Алексей', role: 'engineer', department: 'ИТ-поддержка' },
]

type Load<T> = { state: 'loading' } | { state: 'ready'; value: T } | { state: 'error'; message: string }

function ticketFromPath(): string | null {
  const match = window.location.pathname.match(/^\/tickets\/([^/]+)\/?$/)
  if (!match) return null
  try {
    return decodeURIComponent(match[1])
  } catch {
    return match[1]
  }
}

function isUnmodifiedClick(event: MouseEvent<HTMLAnchorElement>): boolean {
  return event.button === 0 && !event.altKey && !event.ctrlKey && !event.metaKey && !event.shiftKey
}

export function App() {
  const [profile, setProfile] = useState<User | null>(null)
  const [demoMode, setDemoMode] = useState<boolean | null>(null)
  const [loadingProfile, setLoadingProfile] = useState(true)
  const [profileError, setProfileError] = useState('')
  const [tickets, setTickets] = useState<Load<TicketSummary[]>>({ state: 'loading' })
  const [detail, setDetail] = useState<Load<Ticket>>({ state: 'loading' })
  const [selectedTicket, setSelectedTicket] = useState(ticketFromPath)
  const [reload, setReload] = useState(0)
  const [formOpen, setFormOpen] = useState(false)
  const [saving, setSaving] = useState(false)
  const [notice, setNotice] = useState('')
  const profileRequest = useRef(false)
  const restoreProfileFocus = useRef(false)
  const creationRequest = useRef(false)
  const viewVersion = useRef(0)

  const focusProfileButton = useCallback((button: HTMLButtonElement | null) => {
    if (button && restoreProfileFocus.current) {
      restoreProfileFocus.current = false
      if (document.activeElement === document.body) button.focus()
    }
  }, [])

  const clearWorkspace = useCallback(() => {
    viewVersion.current += 1
    setProfile(null)
    setTickets({ state: 'loading' })
    setDetail({ state: 'loading' })
    setFormOpen(false)
    setNotice('')
  }, [])

  useEffect(() => {
    const controller = new AbortController()
    api.me(controller.signal).then(({ profile: currentProfile, demoMode: enabled }) => {
      if (controller.signal.aborted) return
      setProfile(currentProfile)
      setDemoMode(enabled)
    }).catch((error: unknown) => {
      if (!controller.signal.aborted) setProfileError(errorMessage(error))
    }).finally(() => {
      if (!controller.signal.aborted) setLoadingProfile(false)
    })
    return () => controller.abort()
  }, [])

  useEffect(() => {
    function onPopState() {
      viewVersion.current += 1
      setSelectedTicket(ticketFromPath())
      setDetail({ state: 'loading' })
      setFormOpen(false)
    }
    window.addEventListener('popstate', onPopState)
    return () => window.removeEventListener('popstate', onPopState)
  }, [])

  useEffect(() => {
    if (profile?.role !== 'employee' || selectedTicket !== null) return
    const controller = new AbortController()
    const version = viewVersion.current
    const current = () => !controller.signal.aborted && version === viewVersion.current
    setTickets({ state: 'loading' })
    api.tickets(controller.signal).then((items) => {
      if (current()) setTickets({ state: 'ready', value: items })
    }).catch((error: unknown) => {
      if (!current()) return
      if (error instanceof ApiError && error.status === 401) clearWorkspace()
      else setTickets({ state: 'error', message: errorMessage(error) })
    })
    return () => controller.abort()
  }, [profile, selectedTicket, reload, clearWorkspace])

  useEffect(() => {
    if (!profile || selectedTicket === null) return
    const controller = new AbortController()
    const version = viewVersion.current
    const current = () => !controller.signal.aborted && version === viewVersion.current
    setDetail({ state: 'loading' })
    const loadTicket = profile.role === 'engineer' ? api.engineerTicket : api.ticket
    loadTicket(selectedTicket, controller.signal).then((item) => {
      if (current()) setDetail({ state: 'ready', value: item })
    }).catch((error: unknown) => {
      if (!current()) return
      if (error instanceof ApiError && error.status === 401) clearWorkspace()
      else setDetail({ state: 'error', message: errorMessage(error) })
    })
    return () => controller.abort()
  }, [profile, selectedTicket, reload, clearWorkspace])

  async function switchProfile(profileId: string, returnFocus = false) {
    if (profileId === profile?.id || profileRequest.current || creationRequest.current) return
    profileRequest.current = true
    restoreProfileFocus.current = returnFocus
    clearWorkspace()
    setLoadingProfile(true)
    setProfileError('')
    try {
      setProfile(await api.chooseProfile(profileId))
    } catch (error) {
      restoreProfileFocus.current = false
      setProfileError(errorMessage(error))
    } finally {
      profileRequest.current = false
      setLoadingProfile(false)
    }
  }

  function navigate(event: MouseEvent<HTMLAnchorElement>, number: string | null) {
    if (!isUnmodifiedClick(event)) return
    event.preventDefault()
    openTicket(number)
  }

  function openTicket(number: string | null, replace = false) {
    if (number === selectedTicket) return
    viewVersion.current += 1
    const path = number ? ticketPath(number) : '/'
    if (replace) window.history.replaceState(null, '', path)
    else window.history.pushState(null, '', path)
    setSelectedTicket(number)
    setDetail({ state: 'loading' })
    setFormOpen(false)
    window.scrollTo(0, 0)
  }

  function ticketDeleted(number: string) {
    setTickets({ state: 'loading' })
    setNotice(`Заявка ${number} удалена.`)
    openTicket(null, true)
  }

  function sessionCancelled() {
    setNotice('Сеанс отменен. Заявка возвращена в новые заявки.')
    openTicket(null, true)
  }

  async function createTicket(input: TicketInput) {
    if (creationRequest.current || profileRequest.current || profile?.role !== 'employee') return
    creationRequest.current = true
    setSaving(true)
    setNotice('')
    try {
      const item = await api.createTicket(input)
      setFormOpen(false)
      setNotice(`Заявка ${item.ticketNumber} создана и передана в очередь поддержки.`)
      setReload((value) => value + 1)
    } catch (error) {
      if (error instanceof ApiError && error.status === 401) {
        clearWorkspace()
        setProfileError('Выберите профиль заново, чтобы создать заявку.')
      }
      throw error
    } finally {
      creationRequest.current = false
      setSaving(false)
    }
  }

  return (
    <>
      <header className="site-header">
        <div className="site-header-inner">
          <div className="brand-group">
            <a className="brand" href="/" onClick={(event) => navigate(event, null)}>
              <span className="brand-icon" aria-hidden="true"><span /></span>
              <span>ИТ-поддержка</span>
            </a>
            {demoMode && <span className="demo-label">Учебный стенд</span>}
          </div>
          {profile && demoMode && (
            <ProfileMenu
              profile={profile}
              profiles={profiles}
              disabled={saving}
              onButtonReady={focusProfileButton}
              onSelect={(id) => void switchProfile(id, true)}
            />
          )}
        </div>
      </header>

      <main className="workspace" aria-busy={loadingProfile}>
        {loadingProfile ? <p className="state-card muted" role="status">Загрузка профиля…</p> : !profile ? (
          <section className="profile-welcome">
            <h1>{demoMode ? 'Выберите профиль' : 'Вход недоступен'}</h1>
            {demoMode && <p>Используйте учебный профиль, чтобы открыть портал.</p>}
            {demoMode === false && <p>Учебные профили отключены.</p>}
            {profileError && <p className="message failure" role="alert">{profileError}</p>}
            {demoMode && <div className="profile-options">
              {profiles.map((option) => (
                <button key={option.id} type="button" className="profile-option" onClick={() => void switchProfile(option.id)}>
                  <span className="avatar" aria-hidden="true">{option.name[0]}</span>
                  <span className="profile-option-content"><strong>{option.name}</strong><small>{roleLabels[option.role]} · {option.department}</small></span>
                  <span className="profile-arrow" aria-hidden="true">↗</span>
                </button>
              ))}
            </div>}
          </section>
        ) : selectedTicket !== null ? (
          <>
            <a className="back-link" href="/" onClick={(event) => navigate(event, null)}><span aria-hidden="true">←</span> {profile.role === 'engineer' ? 'Очередь поддержки' : 'Мои обращения'}</a>
            {detail.state === 'loading' && <p className="state-card muted" role="status">Загрузка заявки…</p>}
            {detail.state === 'error' && <div className="state-card" role="alert">{detail.message}</div>}
            {detail.state === 'ready' && (
              <TicketCard
                key={`${profile.id}:${detail.value.ticketNumber}`}
                initialTicket={detail.value}
                role={profile.role}
                onUnauthorized={clearWorkspace}
                onDeleted={ticketDeleted}
                onCancelled={sessionCancelled}
              />
            )}
          </>
        ) : profile.role === 'engineer' ? (
          <EngineerDesk key={profile.id} notice={notice} onOpen={navigate} onAssigned={openTicket} onUnauthorized={clearWorkspace} />
        ) : (
          <>
            <div className="page-heading">
              <h1>Мои обращения</h1>
              <button type="button" className="button primary new-ticket" onClick={() => setFormOpen(true)}><span aria-hidden="true">+</span> Новая заявка</button>
            </div>
            {notice && <p role="status" className="message success"><span aria-hidden="true">✓</span> {notice}</p>}
            {tickets.state === 'loading' && <p className="state-card muted" role="status">Загрузка обращений…</p>}
            {tickets.state === 'error' && (
              <div className="state-card" role="alert"><p>{tickets.message}</p><button type="button" className="button secondary" onClick={() => setReload((value) => value + 1)}>Повторить</button></div>
            )}
            {tickets.state === 'ready' && <TicketList tickets={tickets.value} emptyTitle="Заявок пока нет" emptyDescription="Создайте заявку, если вам нужна помощь." onOpen={navigate} />}
            {formOpen && <TicketForm pending={saving} onClose={() => setFormOpen(false)} onSubmit={createTicket} />}
          </>
        )}
      </main>
    </>
  )
}
