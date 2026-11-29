import type { MouseEvent } from 'react'
import type { TicketSummary } from './api'
import { formatWindow } from './time'

const statusLabels = { NEW: 'Новая', IN_PROGRESS: 'В работе', CLOSED: 'Закрыта' }

export function ticketPath(number: string): string {
  return `/tickets/${encodeURIComponent(number)}`
}

export function TicketStatus({ status }: { status: TicketSummary['status'] }) {
  return <span className="status"><span className="status-dot" aria-hidden="true" />{statusLabels[status]}</span>
}

type Props = {
  tickets: TicketSummary[]
  emptyTitle: string
  emptyDescription?: string
} & (
  { onOpen: (event: MouseEvent<HTMLAnchorElement>, number: string) => void; onTake?: never; taking?: never }
  | { onTake: (number: string) => void; taking: string | null; onOpen?: never }
)

export function TicketList({ tickets, emptyTitle, emptyDescription, onOpen, onTake, taking }: Props) {
  if (tickets.length === 0) {
    return <div className="blank-card"><h3>{emptyTitle}</h3>{emptyDescription && <p>{emptyDescription}</p>}</div>
  }

  return (
    <div className="ticket-table">
      <table>
        <thead>
          <tr>
            <th scope="col">Заявка</th>
            <th scope="col">Предложенное время</th>
            <th scope="col">Статус</th>
            <th scope="col">Инженер</th>
            <th scope="col" aria-label="Действие" />
          </tr>
        </thead>
        <tbody>
          {tickets.map((ticket) => {
            const schedule = formatWindow(ticket.proposedStart, ticket.proposedEnd)
            return (
              <tr key={ticket.ticketNumber}>
                <th scope="row" className="ticket-identity">
                  <span className="ticket-number">{ticket.ticketNumber}</span>
                  <span className="ticket-subject">{ticket.subject}</span>
                </th>
                <td data-label="Предложенное время">
                  <span className="schedule-date">{schedule.date}</span>
                  <span className="schedule-time">{schedule.time}</span>
                </td>
                <td data-label="Статус"><TicketStatus status={ticket.status} /></td>
                <td className={ticket.assignedEngineerName ? '' : 'muted'} data-label="Инженер">{ticket.assignedEngineerName ?? 'Не назначен'}</td>
                <td className="ticket-action">
                  {onTake ? (
                    <button
                      type="button"
                      className="button secondary"
                      disabled={taking !== null}
                      onClick={() => onTake(ticket.ticketNumber)}
                    >
                      {taking === ticket.ticketNumber ? 'Назначение...' : 'Взять в работу'}
                    </button>
                  ) : (
                    <a
                      className="open-ticket"
                      href={ticketPath(ticket.ticketNumber)}
                      aria-label={`Открыть карточку ${ticket.ticketNumber}`}
                      onClick={(event) => onOpen(event, ticket.ticketNumber)}
                    >
                      Открыть карточку <span aria-hidden="true">↗</span>
                    </a>
                  )}
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
