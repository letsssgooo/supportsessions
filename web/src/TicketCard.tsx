import { useEffect, useId, useRef, useState, type FormEvent } from 'react'
import { api, ApiError, errorMessage, type Ticket, type User } from './api'
import { TicketStatus } from './TicketList'
import { formatTimestamp, formatWindow } from './time'

function useDeadline(deadline: number | null): boolean {
  const [elapsed, setElapsed] = useState<number | null>(null)
  useEffect(() => {
    if (deadline === null) return
    const end = deadline
    let timer: number | undefined
    function schedule() {
      const remaining = end - performance.now()
      if (remaining <= 0) setElapsed(end)
      else timer = window.setTimeout(schedule, Math.min(remaining, 2_147_483_647))
    }
    schedule()
    return () => window.clearTimeout(timer)
  }, [deadline])

  return deadline !== null && elapsed === deadline
}

const dialogLabels = {
  delete: { title: 'Удалить обращение?', confirm: 'Удалить', pending: 'Удаление...' },
  cancel: { title: 'Отменить сеанс?', confirm: 'Подтвердить отмену', pending: 'Отмена...' },
}

function ActionDialog({ action, ticketNumber, failure, pending, onClose, onConfirm }: {
  action: 'cancel' | 'delete'
  ticketNumber: string
  failure: string
  pending: boolean
  onClose: () => void
  onConfirm: () => void
}) {
  const dialog = useRef<HTMLDialogElement>(null)
  const backButton = useRef<HTMLButtonElement>(null)
  const id = useId()
  const labels = dialogLabels[action]
  const description = action === 'delete'
    ? `Заявка ${ticketNumber} станет недоступна вам и инженеру.`
    : 'Сотрудник увидит, что сеанс отменен. Заявка вернется в новые заявки.'
  useEffect(() => {
    const element = dialog.current
    element?.showModal()
    backButton.current?.focus()
    return () => element?.close()
  }, [])

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!pending) onConfirm()
  }

  return (
    <dialog
      className="ticket-dialog"
      ref={dialog}
      aria-labelledby={`${id}-title`}
      aria-describedby={`${id}-description`}
      closedby={pending ? 'none' : undefined}
      onCancel={(event) => {
        event.preventDefault()
        if (!pending) onClose()
      }}
    >
      <div className="dialog-heading"><h2 id={`${id}-title`}>{labels.title}</h2></div>
      <form onSubmit={submit} aria-busy={pending}>
        <p id={`${id}-description`}>{description}</p>
        {failure && <p className="message failure" role="alert">{failure}</p>}
        <div className="dialog-actions">
          <button type="button" className="button secondary" ref={backButton} disabled={pending} onClick={onClose}>Вернуться</button>
          <button type="submit" className="button primary" disabled={pending}>
            {pending ? labels.pending : labels.confirm}
          </button>
        </div>
      </form>
    </dialog>
  )
}

type Action = 'check' | 'confirm' | 'cancel' | 'complete' | 'delete'

export function TicketCard({ initialTicket, role, onUnauthorized, onDeleted, onCancelled }: {
  initialTicket: Ticket
  role: User['role']
  onUnauthorized: () => void
  onDeleted: (number: string) => void
  onCancelled: () => void
}) {
  const [ticket, setTicket] = useState(initialTicket)
  const [pending, setPending] = useState<Action | null>(null)
  const [failure, setFailure] = useState('')
  const [detailError, setDetailError] = useState('')
  const [confirming, setConfirming] = useState<'cancel' | 'delete' | null>(null)
  const request = useRef<AbortController | null>(null)
  const engineer = role === 'engineer'
  const session = ticket.session
  const hasLiveResult = ticket.sessionResult?.status === 'CONFIRMED' || ticket.sessionResult?.status === 'UPCOMING'
  const deadline = (engineer ? ticket.actionDeadline : ticket.sessionResult?.expiresAt) ?? null
  const expired = useDeadline(deadline)
  const canCancel = ticket.canCancel && !expired
  const canConfirm = ticket.canConfirm && !expired
  const canComplete = engineer && ticket.canComplete && session !== null

  useEffect(() => () => request.current?.abort(), [])

  async function run(action: Action) {
    if (request.current) return
    if ((action === 'confirm' || action === 'cancel') && deadline !== null && performance.now() >= deadline) return
    if (action === 'confirm' && !canConfirm) return
    if (action === 'cancel' && (!canCancel || !session)) return
    if (action === 'complete' && !canComplete) return
    if (action === 'delete' && engineer) return

    const controller = new AbortController()
    const { signal } = controller
    request.current = controller
    setPending(action)
    setFailure('')
    if (action === 'check') setTicket((current) => ({ ...current, sessionResult: null }))

    try {
      try {
        if (action === 'delete') {
          await api.deleteTicket(ticket.ticketNumber, signal)
          if (!signal.aborted) onDeleted(ticket.ticketNumber)
          return
        } else if (action === 'check') {
          const verification = await api.checkSession(ticket.ticketNumber, signal)
          if (!signal.aborted) setTicket((current) => ({ ...current, ...verification }))
        } else if (action === 'confirm') {
          const session = await api.confirmSession(ticket.ticketNumber, signal)
          if (!signal.aborted) setTicket((current) => ({ ...current, session, canConfirm: false, canCancel: true, canComplete: true }))
        } else if (action === 'complete' && session) {
          await api.completeSession(ticket.ticketNumber, session.id, signal)
          if (!signal.aborted) setTicket((current) => ({
            ...current,
            status: 'CLOSED',
            canConfirm: false,
            canCancel: false,
            canComplete: false,
            actionDeadline: undefined,
          }))
        } else if (action === 'cancel' && session) {
          await api.cancelSession(ticket.ticketNumber, session.id, signal)
          if (!signal.aborted) onCancelled()
          return
        }
      } catch (error) {
        if (signal.aborted) return
        if (error instanceof ApiError && error.status === 401) {
          onUnauthorized()
          return
        }
        if ((action === 'check' || action === 'delete') && error instanceof ApiError && error.status === 403) setDetailError(error.message)
        else setFailure(errorMessage(error))
      }

      if (signal.aborted || action === 'check' || action === 'delete') return
      setConfirming(null)
      try {
        const current = await api.engineerTicket(ticket.ticketNumber, signal)
        if (!signal.aborted) setTicket(current)
      } catch (error) {
        if (signal.aborted) return
        if (error instanceof ApiError && error.status === 401) onUnauthorized()
        else if (error instanceof ApiError && error.status === 403) setDetailError(error.message)
        else setFailure((current) => current || errorMessage(error))
      }
    } finally {
      request.current = null
      if (!signal.aborted) setPending(null)
    }
  }

  if (detailError) return <div className="state-card" role="alert">{detailError}</div>

  const proposed = formatWindow(ticket.proposedStart, ticket.proposedEnd)
  const agreed = session ? formatWindow(session.startsAt, session.endsAt) : null
  let sessionStatus = ticket.sessionResult?.message
  if (engineer) {
    if (session?.cancelledAt) sessionStatus = 'Сеанс отменен'
    else if (ticket.status === 'CLOSED') sessionStatus = 'Заявка закрыта'
    else if (expired || (!ticket.canConfirm && !ticket.canCancel)) sessionStatus = 'Согласованное время закончилось'
    else sessionStatus = session ? 'Сеанс подтвержден' : 'Сеанс еще не подтвержден'
  } else if (hasLiveResult && expired) {
    sessionStatus = 'Согласованное время закончилось'
  }

  return (
    <>
      <div className="page-heading detail-heading">
        <div><span className="ticket-number detail-number">{ticket.ticketNumber}</span><h1>{ticket.subject}</h1></div>
        <TicketStatus status={ticket.status} />
      </div>
      <div className="detail-grid">
        <section className="detail-panel">
          <h2>Описание проблемы</h2>
          <p className="ticket-description">{ticket.description}</p>
          {!engineer && (
            <button
              type="button"
              className="button secondary ticket-delete"
              disabled={pending !== null}
              onClick={() => {
                setFailure('')
                setConfirming('delete')
              }}
            >
              Удалить обращение
            </button>
          )}
        </section>
        <section className="detail-panel">
          <h2>Сеанс поддержки</h2>
          <dl className="detail-facts">
            <div><dt>Предложенное время</dt><dd>{proposed.date}<br />{proposed.time}</dd></div>
            {agreed && <div><dt>Согласованное время</dt><dd>{agreed.date}<br />{agreed.time}</dd></div>}
            {engineer && <div><dt>Сотрудник</dt><dd>{ticket.ownerName}</dd></div>}
            <div><dt>Назначенный инженер</dt><dd>{ticket.assignedEngineerName ?? 'Не назначен'}</dd></div>
            <div><dt>Дата создания</dt><dd>{formatTimestamp(ticket.createdAt)}</dd></div>
            {session && <div><dt>Подтвержден</dt><dd>{formatTimestamp(session.confirmedAt)}</dd></div>}
            {engineer && session?.cancelledAt && <div><dt>Отменен</dt><dd>{formatTimestamp(session.cancelledAt)}</dd></div>}
          </dl>
          <div className="session-actions">
            {sessionStatus && <p className="session-result" role="status">{sessionStatus}</p>}
            {failure && confirming !== 'delete' && <p className="message failure" role="alert">{failure}</p>}
            {!engineer && (
              <button type="button" className="button secondary" disabled={pending !== null} onClick={() => void run('check')}>
                {pending === 'check' ? 'Проверка...' : 'Проверить сеанс'}
              </button>
            )}
            {canConfirm && (
              <button type="button" className="button primary" disabled={pending !== null} onClick={() => void run('confirm')}>
                {pending === 'confirm' ? 'Подтверждение...' : 'Подтвердить время'}
              </button>
            )}
            {canComplete && (
              <button type="button" className="button primary" disabled={pending !== null} onClick={() => void run('complete')}>
                {pending === 'complete' ? 'Завершение...' : 'Завершить сеанс'}
              </button>
            )}
            {canCancel && (
              <button type="button" className="button secondary" disabled={pending !== null} onClick={() => setConfirming('cancel')}>
                Отменить сеанс
              </button>
            )}
          </div>
        </section>
      </div>
      {confirming && (confirming === 'delete' || canCancel || pending === 'cancel') && (
        <ActionDialog
          action={confirming}
          ticketNumber={ticket.ticketNumber}
          failure={confirming === 'delete' ? failure : ''}
          pending={pending === confirming}
          onClose={() => {
            if (confirming === 'delete') setFailure('')
            setConfirming(null)
          }}
          onConfirm={() => void run(confirming)}
        />
      )}
    </>
  )
}
