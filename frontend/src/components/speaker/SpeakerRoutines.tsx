import { useState } from 'react'
import useSWR from 'swr'
import { CalendarClock, Pencil, Plus, Trash2 } from 'lucide-react'
import { api } from '@/lib/api'
import { useSpeaker } from '@/hooks/useSpeaker'
import type { SpeakerRoutine } from '@/types/api'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Slider } from '@/components/ui/slider'
import { Switch } from '@/components/ui/switch'
import TimePicker, { formatTime } from '@/components/ui/TimePicker'
import GradientSlider from '@/components/speaker/GradientSlider'
import { DEFAULT_COLOR, HUE_GRADIENT, hsvToCss, saturationGradient } from '@/lib/color'

// The speaker's flags are Monday first
const DAYS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun']
const NO_SOUND = '__none__'

// What a new routine starts as: Brown Noise at 30% from 8 PM until 7 AM,
// every day, with the light off. The volume is held to the speaker's limit,
// and any sound it has stands in if it doesn't offer Brown Noise.
const DEFAULT_SOUND = 'Brown Noise'
const blankRoutine = (sounds: string[], maxVolume: number): SpeakerRoutine => ({
  id: null,
  name: 'Brown noise',
  enabled: true,
  light: 'off',
  hue: DEFAULT_COLOR.hueDeg / 360,
  saturation: DEFAULT_COLOR.satPct / 100,
  brightness: 0.5,
  sound: sounds.includes(DEFAULT_SOUND) ? DEFAULT_SOUND : (sounds[0] ?? ''),
  volume: Math.min(0.3, maxVolume),
  start: '20:00',
  days: [true, true, true, true, true, true, true],
  end_enabled: true,
  end: '07:00',
})

// "Every day", "Mon-Fri", "Sat, Sun", "Never"
function describeDays(days: boolean[]): string {
  const on = DAYS.filter((_, i) => days[i])
  if (on.length === 7) return 'Every day'
  if (on.length === 0) return 'No days'
  if (on.length === 5 && !days[5] && !days[6]) return 'Mon-Fri'
  if (on.length === 2 && days[5] && days[6]) return 'Sat, Sun'
  return on.join(', ')
}

function describe(r: SpeakerRoutine): string {
  const when = r.end_enabled ? `${formatTime(r.start)} to ${formatTime(r.end)}` : `${formatTime(r.start)}, until turned off`
  const light = r.light === 'off' ? 'light off' : 'light on'
  const sound = r.sound ? `${r.sound} ${Math.round(r.volume * 100)}%` : 'no sound'
  return `${when} · ${describeDays(r.days)} · ${light} · ${sound}`
}

// The speaker's own routines. It keeps and runs them, so they go on working
// with this page closed and the bridge off; this page only reads and edits
// them, as the Nanit app does. Starting one turns the speaker on, light and
// sound together.
export default function SpeakerRoutines() {
  const { speaker } = useSpeaker()
  const { data, mutate } = useSWR('/speaker/routines', () => api.getSpeakerRoutines(), {
    refreshInterval: 10000,
    revalidateOnFocus: true,
  })
  const [editing, setEditing] = useState<SpeakerRoutine>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()

  if (!speaker?.enabled) return null

  const run = async (what: () => Promise<unknown>) => {
    setBusy(true)
    setError(undefined)
    try {
      await what()
      return true
    } catch (e) {
      setError(e instanceof Error ? e.message : 'The speaker did not take that')
      return false
    } finally {
      setBusy(false)
    }
  }

  const save = (r: SpeakerRoutine) =>
    run(async () => {
      await mutate(await api.saveSpeakerRoutine(r), { revalidate: false })
    })

  const routines = data?.routines ?? []

  return (
    <section className="space-y-3">
      <div className="space-y-1">
        <h3 className="flex items-center gap-1.5 font-semibold">
          <CalendarClock className="size-4" aria-hidden="true" />
          Sound + Light routines
        </h3>
        <p className="text-xs text-muted-foreground">
          Run by the speaker itself on a schedule, so they keep working with the bridge off. Starting one turns on its
          light and sound.
        </p>
      </div>
      <div className="space-y-3">
        {error && (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}
        {!speaker.connected && !data?.loaded && (
          <p className="text-sm text-muted-foreground">Connect the speaker to see its routines.</p>
        )}
        {speaker.connected && data && !data.loaded && (
          <p className="text-sm text-muted-foreground">Waiting for the speaker to send its routines…</p>
        )}

        {routines.map((r) =>
          editing && editing.id === r.id ? null : (
            <div key={r.id ?? r.name} className="flex items-center gap-3 rounded-md border p-3">
              <div className="min-w-0 flex-1">
                <div className="truncate font-medium">{r.name}</div>
                <div className="text-xs text-muted-foreground">{describe(r)}</div>
              </div>
              <Switch
                checked={r.enabled}
                disabled={busy || !speaker.connected}
                aria-label={`${r.name} on or off`}
                onCheckedChange={(on) => save({ ...r, enabled: on })}
              />
              <Button variant="ghost" size="icon" aria-label={`Edit ${r.name}`} onClick={() => setEditing({ ...r })}>
                <Pencil className="size-4" />
              </Button>
              <Button
                variant="ghost"
                size="icon"
                aria-label={`Delete ${r.name}`}
                disabled={busy || !speaker.connected || r.id === null}
                onClick={() => {
                  if (r.id === null || !window.confirm(`Delete “${r.name}” from the speaker?`)) return
                  void run(async () => mutate(await api.deleteSpeakerRoutine(r.id!), { revalidate: false }))
                }}
              >
                <Trash2 className="size-4" />
              </Button>
            </div>
          )
        )}

        {editing ? (
          <RoutineEditor
            routine={editing}
            sounds={speaker.sounds}
            maxVolume={speaker.max_volume || 1}
            busy={busy}
            onCancel={() => setEditing(undefined)}
            onSave={async (r) => {
              if (await save(r)) setEditing(undefined)
            }}
          />
        ) : (
          <Button variant="outline" size="sm" disabled={!speaker.connected} onClick={() => setEditing(blankRoutine(speaker.sounds, speaker.max_volume || 1))}>
            <Plus className="size-4" /> New routine
          </Button>
        )}
      </div>
    </section>
  )
}

interface EditorProps {
  routine: SpeakerRoutine
  sounds: string[]
  maxVolume: number
  busy: boolean
  onCancel: () => void
  onSave: (r: SpeakerRoutine) => void
}

function RoutineEditor({ routine, sounds, maxVolume, busy, onCancel, onSave }: EditorProps) {
  const [r, setR] = useState(routine)
  const set = (patch: Partial<SpeakerRoutine>) => setR((cur) => ({ ...cur, ...patch }))
  const hueDeg = Math.round(r.hue * 360)
  const satPct = Math.round(r.saturation * 100)
  const noDays = !r.days.some(Boolean)
  const soundList = r.sound && !sounds.includes(r.sound) ? [r.sound, ...sounds] : sounds

  return (
    <div className="space-y-4 rounded-md border p-3">
      <Input
        value={r.name}
        maxLength={32}
        aria-label="Routine name"
        onChange={(e) => set({ name: e.target.value })}
      />

      <div className="flex flex-wrap items-center gap-4">
        <div className="space-y-1">
          <div className="text-xs text-muted-foreground">Start</div>
          <TimePicker value={r.start} label="Start time" onChange={(start) => set({ start })} />
        </div>
        <div className="space-y-1">
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            <Label htmlFor="routine-end">End time</Label>
            <Switch id="routine-end" checked={r.end_enabled} onCheckedChange={(on) => set({ end_enabled: on })} />
          </div>
          <TimePicker value={r.end} label="End time" disabled={!r.end_enabled} onChange={(end) => set({ end })} />
        </div>
      </div>
      <p className="text-xs text-muted-foreground">
        {r.end_enabled ? `${formatTime(r.start)} to ${formatTime(r.end)}` : `${formatTime(r.start)} until you turn off the device`}
      </p>

      <fieldset className="flex gap-1">
        <legend className="sr-only">Days</legend>
        {DAYS.map((name, i) => (
          <Button
            key={name}
            type="button"
            size="sm"
            className="flex-1 px-0"
            variant={r.days[i] ? 'default' : 'outline'}
            aria-pressed={r.days[i]}
            onClick={() => set({ days: r.days.map((on, j) => (j === i ? !on : on)) })}
          >
            {name}
          </Button>
        ))}
      </fieldset>

      <div className="space-y-2">
        <div className="text-xs font-medium">Light</div>
        <Select value={r.light} onValueChange={(light) => set({ light })}>
          <SelectTrigger aria-label="Light">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="off">Off</SelectItem>
            <SelectItem value="default">On, default color</SelectItem>
            <SelectItem value="color">On, choose a color</SelectItem>
          </SelectContent>
        </Select>
        {r.light === 'color' && (
          <>
            <GradientSlider
              label="Hue"
              gradient={HUE_GRADIENT}
              min={0}
              max={360}
              value={hueDeg}
              display={`${hueDeg}°`}
              onChange={(v) => set({ hue: v / 360 })}
              onCommit={(v) => set({ hue: v / 360 })}
            />
            <GradientSlider
              label="Saturation"
              gradient={saturationGradient(hueDeg)}
              min={0}
              max={100}
              value={satPct}
              display={`${satPct}%`}
              onChange={(v) => set({ saturation: v / 100 })}
              onCommit={(v) => set({ saturation: v / 100 })}
            />
            <div className="h-5 rounded-md border" style={{ background: hsvToCss(hueDeg, satPct) }} aria-hidden="true" />
          </>
        )}
        {r.light !== 'off' && (
          <div className="flex items-center gap-3">
            <span className="w-20 shrink-0 text-xs text-muted-foreground">Brightness</span>
            <Slider
              min={1}
              max={100}
              step={1}
              value={[Math.max(1, Math.round(r.brightness * 100))]}
              aria-label="Brightness"
              onValueChange={([v]) => set({ brightness: v / 100 })}
            />
            <span className="w-10 text-right text-xs tabular-nums">{Math.round(r.brightness * 100)}%</span>
          </div>
        )}
      </div>

      <div className="space-y-2">
        <div className="text-xs font-medium">Sound</div>
        <Select
          value={r.sound === '' ? NO_SOUND : r.sound}
          onValueChange={(v) => set(v === NO_SOUND ? { sound: '' } : { sound: v, volume: Math.min(r.volume || 0.2, maxVolume) })}
        >
          <SelectTrigger aria-label="Sound">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={NO_SOUND}>No sound (stops one that is playing)</SelectItem>
            {soundList.map((n) => (
              <SelectItem key={n} value={n}>
                {n}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        {r.sound !== '' && (
          <div className="flex items-center gap-3">
            <span className="w-20 shrink-0 text-xs text-muted-foreground">Volume</span>
            <Slider
              min={0}
              max={maxVolume}
              step={0.01}
              value={[Math.min(r.volume, maxVolume)]}
              aria-label="Volume"
              onValueChange={([v]) => set({ volume: v })}
            />
            <span className="w-10 text-right text-xs tabular-nums">{Math.round(r.volume * 100)}%</span>
          </div>
        )}
      </div>

      <div className="flex gap-2">
        <Button disabled={busy || noDays || r.name.trim() === ''} onClick={() => onSave({ ...r, name: r.name.trim() })}>
          {busy ? 'Saving…' : 'Save routine'}
        </Button>
        <Button variant="ghost" disabled={busy} onClick={onCancel}>
          Cancel
        </Button>
      </div>
      {noDays && <p className="text-xs text-destructive">Pick at least one day.</p>}
    </div>
  )
}
