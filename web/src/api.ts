export type User = {
  id: string
  name: string
  role: 'employee' | 'engineer'
  department: string
}

export type TicketSummary = {
  ticketNumber: string
  subject: string
  proposedStart: string
  proposedEnd: string
  status: 'NEW' | 'IN_PROGRESS' | 'CLOSED'
  assignedEngineerName: string | null
  createdAt: string
}

export type SupportSession = {
  id: string
  startsAt: string
  endsAt: string
  confirmedAt: string
  confirmedByEngineerId: string
  cancelledAt: string | null
  cancelledByEngineerId: string | null
}

export type SessionResult = {
  status: 'NO_ENGINEER' | 'UNCONFIRMED' | 'UPCOMING' | 'CONFIRMED' | 'CANCELLED' | 'EXPIRED' | 'CLOSED'
  message: string
  // Browser monotonic deadline derived from the server response.
  expiresAt: number | null
}

type SessionResultResponse = Omit<SessionResult, 'expiresAt'> & { expiresInMs?: number }

type Cancellation = {
  status: 'CANCELLED'
  cancelledAt: string
  cancelledByEngineerId: string
}

export type Ticket = TicketSummary & {
  description: string
  ownerName: string
  session: SupportSession | null
  sessionResult: SessionResult | null
  canConfirm: boolean
  canCancel: boolean
  canComplete: boolean
  actionDeadline?: number
}

type TicketResponse = Omit<Ticket, 'sessionResult' | 'actionDeadline'> & {
  sessionResult: SessionResultResponse | null
  actionExpiresInMs?: number
}

type SessionCheckResponse = SessionResultResponse & Pick<Ticket, 'assignedEngineerName' | 'session'> & {
  ticketStatus: Ticket['status']
}

export type EngineerTickets = {
  queue: TicketSummary[]
  assigned: TicketSummary[]
}

export type TicketInput = {
  subject: string
  description: string
  proposedStart: string
  proposedEnd: string
}

export type FieldErrors = Partial<Record<keyof TicketInput, string>>

export class ApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly fields: FieldErrors = {},
  ) {
    super(message)
    this.name = 'ApiError'
  }
}

export function errorMessage(error: unknown): string {
  return error instanceof ApiError ? error.message : 'Не удалось связаться с порталом. Попробуйте еще раз.'
}

async function send(path: string, init?: RequestInit, allowedStatus?: number): Promise<Response> {
  const result = await fetch(path, { credentials: 'same-origin', ...init })
  if (!result.ok && result.status !== allowedStatus) {
    const payload = await result.json().catch(() => null) as
      { message?: string; fields?: FieldErrors } | null
    throw new ApiError(payload?.message || 'Не удалось выполнить запрос. Попробуйте еще раз.', result.status, payload?.fields)
  }
  return result
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  return (await send(path, init)).json() as Promise<T>
}

function post<T>(path: string, body: object): Promise<T> {
  return request<T>(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

function ticketURL(number: string): string {
  return `/api/tickets/${encodeURIComponent(number)}`
}

function engineerTicketURL(number: string): string {
  return `/api/engineer/tickets/${encodeURIComponent(number)}`
}

function receiveSessionResult({ expiresInMs, ...result }: SessionResultResponse): SessionResult {
  return { ...result, expiresAt: expiresInMs === undefined ? null : performance.now() + expiresInMs }
}

export const api = {
  me: async (signal: AbortSignal): Promise<{ profile: User | null; demoMode: boolean }> => {
    const response = await send('/api/me', { signal }, 401)
    const profile = response.ok ? await response.json() as User : null
    return { profile, demoMode: response.headers.get('X-Demo-Mode') === 'true' }
  },
  chooseProfile: (profileId: string) => post<User>('/api/demo/session', { profileId }),
  tickets: (signal: AbortSignal) => request<TicketSummary[]>('/api/tickets', { signal }),
  ticket: async (number: string, signal: AbortSignal): Promise<Ticket> => {
    const ticket = await request<TicketResponse>(ticketURL(number), { signal })
    return { ...ticket, sessionResult: ticket.sessionResult && receiveSessionResult(ticket.sessionResult) }
  },
  createTicket: (input: TicketInput) => post<Ticket>('/api/tickets', input),
  deleteTicket: async (number: string, signal: AbortSignal) => {
    await send(ticketURL(number), { method: 'DELETE', signal })
  },
  engineerTickets: (signal: AbortSignal) => request<EngineerTickets>('/api/engineer/tickets', { signal }),
  engineerTicket: async (number: string, signal: AbortSignal): Promise<Ticket> => {
    const { actionExpiresInMs, sessionResult, ...ticket } = await request<TicketResponse>(engineerTicketURL(number), { signal })
    return {
      ...ticket,
      sessionResult: sessionResult && receiveSessionResult(sessionResult),
      actionDeadline: actionExpiresInMs === undefined ? undefined : performance.now() + actionExpiresInMs,
    }
  },
  takeTicket: async (number: string, signal: AbortSignal) => {
    await send(`${engineerTicketURL(number)}/take`, { method: 'POST', signal })
  },
  confirmSession: (number: string, signal: AbortSignal) =>
    request<SupportSession>(`${ticketURL(number)}/session/confirm`, { method: 'POST', signal }),
  cancelSession: (number: string, sessionID: string, signal: AbortSignal) =>
    request<Cancellation>(`${ticketURL(number)}/sessions/${encodeURIComponent(sessionID)}/cancel`, { method: 'POST', signal }),
  completeSession: async (number: string, sessionID: string, signal: AbortSignal) => {
    await send(`${ticketURL(number)}/sessions/${encodeURIComponent(sessionID)}/complete`, { method: 'POST', signal })
  },
  checkSession: async (number: string, signal: AbortSignal) => {
    const { ticketStatus, assignedEngineerName, session, ...result } = await request<SessionCheckResponse>(
      `${ticketURL(number)}/session/check`, { signal },
    )
    return { status: ticketStatus, assignedEngineerName, session, sessionResult: receiveSessionResult(result) }
  },
}
