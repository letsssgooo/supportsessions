import type { FieldErrors, TicketInput } from './api'

const timestamp = new Intl.DateTimeFormat('ru-RU', {
  dateStyle: 'medium',
  timeStyle: 'short',
})

const calendarDate = new Intl.DateTimeFormat('ru-RU', {
  day: 'numeric',
  month: 'long',
  year: 'numeric',
})

const clockTime = new Intl.DateTimeFormat('ru-RU', {
  hour: '2-digit',
  minute: '2-digit',
})

export function formatTimestamp(value: string): string {
  return timestamp.format(new Date(value))
}

export function formatWindow(startValue: string, endValue: string): { date: string; time: string } {
  const start = new Date(startValue)
  const end = new Date(endValue)
  const date = calendarDate.format(start)
  if (date !== calendarDate.format(end)) {
    return { date, time: `${clockTime.format(start)} - ${timestamp.format(end)}` }
  }
  return { date, time: `${clockTime.format(start)} - ${clockTime.format(end)}` }
}

function localDateTime(value: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${value.getFullYear()}-${pad(value.getMonth() + 1)}-${pad(value.getDate())}T${pad(value.getHours())}:${pad(value.getMinutes())}`
}

export const timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone

export function newTicketDraft(): TicketInput {
  const now = Date.now()
  return {
    subject: '',
    description: '',
    proposedStart: localDateTime(new Date(now + 60 * 60_000)),
    proposedEnd: localDateTime(new Date(now + 90 * 60_000)),
  }
}

export function validateDraft(draft: TicketInput, now: number): FieldErrors {
  const errors: FieldErrors = {}
  const subjectLength = [...draft.subject.trim()].length
  const descriptionLength = [...draft.description.trim()].length
  const start = Date.parse(draft.proposedStart)
  const end = Date.parse(draft.proposedEnd)

  if (subjectLength < 5 || subjectLength > 120) errors.subject = 'Укажите тему от 5 до 120 символов.'
  if (descriptionLength < 10 || descriptionLength > 1000) errors.description = 'Укажите описание от 10 до 1000 символов.'
  if (!Number.isFinite(start)) errors.proposedStart = 'Выберите дату и время начала.'
  else if (start < now) errors.proposedStart = 'Время начала уже прошло.'

  if (!Number.isFinite(end)) errors.proposedEnd = 'Выберите дату и время окончания.'
  else if (Number.isFinite(start) && end - start < 15 * 60_000) {
    errors.proposedEnd = 'Между началом и окончанием должно быть не менее 15 минут.'
  }

  return errors
}

export function ticketPayload(draft: TicketInput): TicketInput {
  return {
    subject: draft.subject.trim(),
    description: draft.description.trim(),
    proposedStart: new Date(draft.proposedStart).toISOString(),
    proposedEnd: new Date(draft.proposedEnd).toISOString(),
  }
}
