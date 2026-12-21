import { getContext, setContext } from 'svelte'

export type DetailPropertyAttachPayload = {
  fieldName: string
  fieldType?: string
  origin?: string
  valueText: string
}

export type DetailPropertyAttachContext = {
  readonly canAttach: boolean
  isAttached: (payload: DetailPropertyAttachPayload) => boolean
  toggleAttach: (payload: DetailPropertyAttachPayload) => void
}

const DETAIL_PROPERTY_ATTACH_KEY = Symbol('detail-property-attach')

export function setDetailPropertyAttachContext(
  context: DetailPropertyAttachContext
): void {
  setContext(DETAIL_PROPERTY_ATTACH_KEY, context)
}

export function getDetailPropertyAttachContext():
  DetailPropertyAttachContext | undefined {
  return getContext<DetailPropertyAttachContext | undefined>(
    DETAIL_PROPERTY_ATTACH_KEY
  )
}
