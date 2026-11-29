import { useEffect, useRef, useState, type MouseEvent } from 'react'
import { api, ApiError, errorMessage, type EngineerTickets } from './api'
import { TicketList } from './TicketList'

type Props = {
  notice: string
  onOpen: (event: MouseEvent<HTMLAnchorElement>, number: string) => void
  onAssigned: (number: string) => void
  onUnauthorized: () => void
}

export function EngineerDesk({ notice, onOpen, onAssigned, onUnauthorized }: Props) {
  const [tickets, setTickets] = useState<EngineerTickets | null>(null)
  const [loading, setLoading] = useState(true)
  const [reload, setReload] = useState(0)
  const [loadError, setLoadError] = useState('')
  const [takeError, setTakeError] = useState('')
  const [taking, setTaking] = useState<string | null>(null)
  const takeRequest = useRef<AbortController | null>(null)

  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    setLoadError('')
    api.engineerTickets(controller.signal).then((result) => {
      if (!controller.signal.aborted) setTickets(result)
    }).catch((error: unknown) => {
      if (controller.signal.aborted) return
      if (error instanceof ApiError && error.status === 401) onUnauthorized()
      else setLoadError(errorMessage(error))
    }).finally(() => {
      if (!controller.signal.aborted) setLoading(false)
    })
    return () => controller.abort()
  }, [onUnauthorized, reload])

  useEffect(() => () => takeRequest.current?.abort(), [])

  async function take(number: string) {
    if (takeRequest.current || loading) return
    const controller = new AbortController()
    takeRequest.current = controller
    setTaking(number)
    setTakeError('')
    try {
      await api.takeTicket(number, controller.signal)
      if (!controller.signal.aborted) onAssigned(number)
    } catch (error) {
      if (controller.signal.aborted) return
      if (error instanceof ApiError && error.status === 401) onUnauthorized()
      else {
        setTakeError(errorMessage(error))
        setReload((value) => value + 1)
      }
    } finally {
      takeRequest.current = null
      if (!controller.signal.aborted) setTaking(null)
    }
  }

  return (
    <>
      <div className="page-heading"><h1>Очередь поддержки</h1></div>
      {notice && <p role="status" className="message success"><span aria-hidden="true">✓</span> {notice}</p>}
      {takeError && <p className="message failure" role="alert">{takeError}</p>}
      {loading && <p className="state-card muted" role="status">Загрузка заявок...</p>}
      {loadError && (
        <div className="state-card" role="alert">
          <p>{loadError}</p>
          <button type="button" className="button secondary" onClick={() => setReload((value) => value + 1)}>Повторить</button>
        </div>
      )}
      {!loading && !loadError && tickets && (
        <div className="engineer-queues">
          <section aria-labelledby="new-tickets-title">
            <h2 id="new-tickets-title">Новые заявки</h2>
            <TicketList tickets={tickets.queue} emptyTitle="Новых заявок пока нет" onTake={(number) => void take(number)} taking={taking} />
          </section>
          <section aria-labelledby="assigned-tickets-title">
            <h2 id="assigned-tickets-title">Мои заявки</h2>
            <TicketList tickets={tickets.assigned} emptyTitle="У вас пока нет назначенных заявок" onOpen={onOpen} />
          </section>
        </div>
      )}
    </>
  )
}
