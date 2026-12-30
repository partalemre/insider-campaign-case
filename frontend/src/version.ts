// A tab that was opened before the app was updated still runs the old page.
// The build writes its id into the page (vite.config.ts) and the server says
// with every answer which build it serves, so the tab can tell, and reloads.
// The step is in the address, so a reload opens the same one.

// A text field of the page, as far as this decision needs it.
export interface Field {
  text: string
  // A field that cannot be written in holds nothing that could be lost.
  readOnly: boolean
  // The marketer is in it: the window is in front and the field has the focus.
  inUse: boolean
}

// Whether the tab reloads now. `own` is the build of this page and `served`
// the one the server has; empty or null is "not known", which is never a
// reason. A field that is in use or has text in it holds the reload back
// until it is over: whether that text is stored somewhere is not asked.
export const mustReload = (own: string, served: string | null, fields: Field[]): boolean =>
  own !== '' && !!served && served !== own && !fields.some((field) => !field.readOnly && (field.inUse || field.text !== ''))

// The build this page came from; empty when the page was not built.
export const ownBuild = (): string => document.querySelector<HTMLMetaElement>('meta[name="build"]')?.content ?? ''

export const fieldsOfThePage = (): Field[] =>
  [...document.querySelectorAll<HTMLInputElement | HTMLTextAreaElement>('textarea, input:not([type="radio"])')].map((field) => ({
    text: field.value,
    readOnly: field.readOnly,
    inUse: document.hasFocus() && document.activeElement === field,
  }))
