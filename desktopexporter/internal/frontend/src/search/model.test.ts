import { describe, expect, it } from 'vitest'
import { builtinFieldReference } from './model'

describe('builtinFieldReference', () => {
  it('maps telemetry dotted prefixes to their matching ValueOwner', () => {
    expect(
      builtinFieldReference('resource.droppedAttributesCount', 'span')
    ).toEqual({
      owner: 'resource',
      path: ['droppedAttributesCount'],
    })
    expect(builtinFieldReference('scope.name', 'log')).toEqual({
      owner: 'scope',
      path: ['name'],
    })
    expect(builtinFieldReference('event.name', 'span')).toEqual({
      owner: 'event',
      path: ['name'],
    })
    expect(builtinFieldReference('link.traceID', 'span')).toEqual({
      owner: 'link',
      path: ['traceID'],
    })
  })

  it('keeps unprefixed and non-telemetry-prefix field names under the supplied owner', () => {
    expect(builtinFieldReference('name', 'metric')).toEqual({
      owner: 'metric',
      path: ['name'],
    })
    expect(builtinFieldReference('service.name', 'span')).toEqual({
      owner: 'span',
      path: ['service.name'],
    })
  })
})
