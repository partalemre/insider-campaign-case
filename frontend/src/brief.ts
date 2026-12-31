import type { Campaign } from './api'

// The brief in the field of step 1, and the brief of the campaign it was
// read from or typed over, with the version of that moment.
export interface BriefDraft {
  text: string
  base: string
  version: number
}

type Stored = Pick<Campaign, 'brief' | 'version'>

export const briefOf = (campaign: Stored | null): BriefDraft => ({ text: campaign?.brief ?? '', base: campaign?.brief ?? '', version: campaign?.version ?? 0 })

// A newer view of the campaign arrived. As long as nothing was typed the
// field shows the brief of now. What was typed stays, and as long as the
// brief under it is still the same it is for the new version. When the brief
// was changed elsewhere it keeps the version it was typed over: the server
// then refuses it, and nothing is overwritten unseen.
export function followed(mine: BriefDraft, campaign: Stored): BriefDraft {
  if (mine.text === mine.base) return briefOf(campaign)
  if (campaign.brief === mine.base || campaign.brief === mine.text.trim()) return { ...mine, base: campaign.brief, version: campaign.version }
  return mine
}
