import useSWR from 'swr'
import { api } from '@/lib/api'
import type { SpeakerStatus } from '@/types/api'

// The Nanit Sound + Light's status. Reading it only asks the bridge for what
// the speaker last said, so polling is cheap and sends the speaker nothing.
export function useSpeaker() {
  const { data, error, mutate } = useSWR<SpeakerStatus>('/speaker', () => api.getSpeaker(), {
    refreshInterval: 3000,
    revalidateOnFocus: true,
  })
  return { speaker: data, error, update: mutate }
}
