import { useEffect, useRef, useState, type FormEvent } from 'react'
import { ApiError, type FieldErrors, type TicketInput } from './api'
import { newTicketDraft, ticketPayload, timeZone, validateDraft } from './time'

type Props = {
  pending: boolean
  onClose: () => void
  onSubmit: (input: TicketInput) => Promise<void>
}

export function TicketForm({ pending, onClose, onSubmit }: Props) {
  const dialog = useRef<HTMLDialogElement>(null)
  const subject = useRef<HTMLInputElement>(null)
  const [draft, setDraft] = useState(newTicketDraft)
  const [errors, setErrors] = useState<FieldErrors>({})
  const [failure, setFailure] = useState('')

  useEffect(() => {
    const formDialog = dialog.current
    if (formDialog && !formDialog.open) formDialog.showModal()
    subject.current?.focus()
    return () => formDialog?.close()
  }, [])

  function update(field: keyof TicketInput, value: string) {
    setDraft((current) => ({ ...current, [field]: value }))
    setErrors((current) => ({ ...current, [field]: undefined }))
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending) return
    setFailure('')
    const validation = validateDraft(draft, Date.now())
    setErrors(validation)
    const firstError = Object.keys(validation)[0]
    if (firstError) {
      dialog.current?.querySelector<HTMLElement>(`[name="${firstError}"]`)?.focus()
      return
    }

    try {
      await onSubmit(ticketPayload(draft))
    } catch (error) {
      if (error instanceof ApiError && Object.keys(error.fields).length > 0) {
        setErrors(error.fields)
      } else {
        setFailure(error instanceof ApiError ? error.message : 'Не удалось отправить заявку. Попробуйте еще раз.')
      }
    }
  }

  function fieldError(name: keyof TicketInput) {
    return errors[name] && <span className="field-error" id={`${name}-error`} role="alert">{errors[name]}</span>
  }

  function dateField(name: 'proposedStart' | 'proposedEnd', label: string) {
    return (
      <label className="field" htmlFor={name}>
        <span>{label}</span>
        <input
          type="datetime-local"
          id={name}
          name={name}
          value={draft[name]}
          aria-invalid={Boolean(errors[name])}
          aria-describedby={errors[name] ? `${name}-error` : 'form-timezone'}
          onChange={(event) => update(name, event.target.value)}
          required
        />
        {fieldError(name)}
      </label>
    )
  }

  return (
    <dialog
      ref={dialog}
      className="ticket-dialog"
      aria-labelledby="new-ticket-title"
      closedby={pending ? 'none' : undefined}
      onCancel={(event) => {
        event.preventDefault()
        if (!pending) onClose()
      }}
    >
      <div className="dialog-heading">
        <h2 id="new-ticket-title">Новая заявка</h2>
        <button type="button" className="button-icon" aria-label="Закрыть форму" onClick={onClose} disabled={pending}>×</button>
      </div>
      <form noValidate onSubmit={submit} aria-busy={pending}>
        <fieldset disabled={pending}>
          <label className="field" htmlFor="subject">
            <span>Тема обращения</span>
            <input
              ref={subject}
              id="subject"
              name="subject"
              value={draft.subject}
              placeholder="Например, не печатает принтер"
              aria-invalid={Boolean(errors.subject)}
              aria-describedby={errors.subject ? 'subject-error' : undefined}
              onChange={(event) => update('subject', event.target.value)}
              required
            />
            {fieldError('subject')}
          </label>
          <label className="field" htmlFor="description">
            <span>Описание проблемы</span>
            <textarea
              id="description"
              name="description"
              value={draft.description}
              rows={4}
              placeholder="Расскажите, что произошло"
              aria-invalid={Boolean(errors.description)}
              aria-describedby={errors.description ? 'description-error' : undefined}
              onChange={(event) => update('description', event.target.value)}
              required
            />
            {fieldError('description')}
          </label>
          <div className="form-time">
            <div className="form-time-heading">
              <h3>Удобное время помощи</h3>
              <span id="form-timezone">{timeZone}</span>
            </div>
            <div className="date-fields">
              {dateField('proposedStart', 'Начало сеанса')}
              {dateField('proposedEnd', 'Окончание сеанса')}
            </div>
          </div>
        </fieldset>
        {failure && <p role="alert" className="message failure">{failure}</p>}
        <div className="dialog-actions">
          <button type="button" className="button secondary" onClick={onClose} disabled={pending}>Закрыть</button>
          <button type="submit" className="button primary" disabled={pending}>{pending ? 'Отправка...' : 'Создать заявку'}</button>
        </div>
      </form>
    </dialog>
  )
}
