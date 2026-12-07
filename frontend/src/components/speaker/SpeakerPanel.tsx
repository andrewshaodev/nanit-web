import { useEffect, useState } from 'react'
import { KeyedMutator } from 'swr'
import {
  ChevronDown,
  ChevronRight,
  ChevronUp,
  CircleAlert,
  Lightbulb,
  Loader2,
  Play,
  Power,
  RefreshCw,
  Speaker,
  Square,
  Volume1,
} from 'lucide-react'
import { api } from '@/lib/api'
import { useSpeaker } from '@/hooks/useSpeaker'
import type { SpeakerStatus } from '@/types/api'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Slider } from '@/components/ui/slider'
import { DEFAULT_COLOR, HUE_GRADIENT, brightnessGradient, hsvToCss, saturationGradient } from '@/lib/color'
import GradientSlider from '@/components/speaker/GradientSlider'

type Busy =
  | 'power-on'
  | 'power-off'
  | 'light'
  | 'brightness'
  | 'color'
  | 'volume'
  | 'play'
  | 'stop'
  | 'refresh'
  | 'settings'
  | 'forget'

// After it is told to stop (the app's "No sound"), the speaker goes quiet
// almost at once, and doesn't say when it has. The page waits this long before
// offering Play again, so a quick second press can't land on the sound still
// ending.
const WIND_DOWN_SECONDS = 2

// Where the card sits among the dashboard's cards: like a camera's, it can be
// collapsed to its header and moved up and down (left undefined at an end)
interface LayoutProps {
  collapsed?: boolean
  onToggleCollapsed?: () => void
  onMoveUp?: () => void
  onMoveDown?: () => void
}

// (aria-expanded: shadcn's ghost button highlights an open disclosure, which
// here is every expanded card)
const headerButton = 'aria-expanded:bg-transparent aria-expanded:hover:bg-accent'

// The Nanit Sound + Light's controls. It dials into the bridge, so this shows
// nothing unless the bridge was started with NANIT_SPEAKER_ADDR. Nothing is
// sent to the speaker until a control here is used. Its schedules are in
// Settings.
export default function SpeakerPanel(layout: LayoutProps) {
  const { speaker, update } = useSpeaker()
  if (!speaker?.enabled) return null
  return <SpeakerCard speaker={speaker} update={update} {...layout} />
}

function SpeakerCard({
  speaker,
  update,
  collapsed = false,
  onToggleCollapsed,
  onMoveUp,
  onMoveDown,
}: { speaker: SpeakerStatus; update: KeyedMutator<SpeakerStatus> } & LayoutProps) {
  const [busy, setBusy] = useState<Busy | null>(null)
  const [actionError, setActionError] = useState<string>()
  // Only set while a slider is being dragged; otherwise the speaker's value
  const [dragVolume, setDragVolume] = useState<number>()
  const [dragBrightness, setDragBrightness] = useState<number>()
  const [dragHue, setDragHue] = useState<number>()
  const [dragSat, setDragSat] = useState<number>()
  const [sound, setSound] = useState<string>()
  const [showSettings, setShowSettings] = useState(false)
  const [serial, setSerial] = useState<string>()
  const [token, setToken] = useState('')
  const [confirmForget, setConfirmForget] = useState(false)
  // When the sound being stopped should be quiet (ms since the epoch; 0 when
  // none is), and the clock the countdown reads
  const [windDownEnd, setWindDownEnd] = useState(0)
  const [now, setNow] = useState(() => Date.now())

  const startWindDown = () => {
    const t = Date.now()
    setNow(t)
    setWindDownEnd(t + WIND_DOWN_SECONDS * 1000)
  }
  useEffect(() => {
    if (!windDownEnd) return
    const id = setInterval(() => {
      const t = Date.now()
      setNow(t)
      if (t >= windDownEnd) clearInterval(id)
    }, 250)
    return () => clearInterval(id)
  }, [windDownEnd])
  const windDownLeft = Math.max(0, Math.ceil((windDownEnd - now) / 1000))
  const windingDown = windDownLeft > 0

  const connected = speaker.connected
  // The sound this page started and hasn't stopped: the speaker doesn't say
  // whether one is playing, so a sound that ends by itself still shows
  const playing = speaker.playing
  const powerOn = speaker.power_on === true
  const powerOff = speaker.power_on === false
  const lightOn = speaker.light_on === true
  const maxVolumePct = Math.max(1, Math.round(speaker.max_volume * 100))
  const reportedVolumePct = speaker.volume != null ? Math.round(speaker.volume * 100) : undefined
  // A speaker already louder than the limit shows at the limit
  const volumePct = dragVolume ?? (reportedVolumePct !== undefined ? Math.min(reportedVolumePct, maxVolumePct) : undefined)
  const brightnessPct = dragBrightness ?? (speaker.brightness != null ? Math.round(speaker.brightness * 100) : undefined)
  // The light's color: hue in degrees, saturation in percent
  const hueDeg = dragHue ?? (speaker.hue != null ? Math.round(speaker.hue * 360) : undefined)
  const satPct = dragSat ?? (speaker.saturation != null ? Math.round(speaker.saturation * 100) : undefined)
  const selected = sound ?? (speaker.sounds.includes(speaker.sound) ? speaker.sound : speaker.sounds[0])

  const run = async (kind: Busy, action: () => Promise<SpeakerStatus>) => {
    setBusy(kind)
    setActionError(undefined)
    try {
      await update(await action(), { revalidate: false })
    } catch (e) {
      setActionError(e instanceof Error ? e.message : 'The speaker did not respond')
    } finally {
      setBusy(null)
    }
  }

  const disabled = !connected || busy !== null
  const settingsOpen = showSettings || !speaker.configured

  const saveSettings = (e: React.FormEvent) => {
    e.preventDefault()
    const newSerial = (serial ?? speaker.serial).trim()
    run('settings', async () => {
      const status = await api.saveSpeakerSettings({
        serial: newSerial && newSerial !== speaker.serial ? newSerial : null,
        token: token ? token : null,
      })
      setToken('')
      setSerial(undefined)
      setShowSettings(false)
      return status
    })
  }

  return (
    // No padding or gap of its own: the header runs edge to edge, as a camera's does
    <Card className="gap-0 py-0">
      <div className={`bg-ctp-mauve/10 px-2 py-1.5 ${collapsed ? '' : 'border-b border-ctp-mauve/25'}`}>
        <div className="flex items-center justify-between gap-3">
          <div className="flex min-w-0 items-center gap-1">
            {onToggleCollapsed && (
              <Button
                variant="ghost"
                size="icon-sm"
                className={headerButton}
                onClick={onToggleCollapsed}
                aria-expanded={!collapsed}
                aria-label={`${collapsed ? 'Expand' : 'Collapse'} Sound + Light`}
                title={collapsed ? 'Expand' : 'Collapse'}
              >
                {collapsed ? <ChevronRight /> : <ChevronDown />}
              </Button>
            )}
            <Speaker className="size-4 shrink-0 text-ctp-mauve" aria-hidden="true" />
            <h2 className="ml-1 truncate font-semibold">Sound + Light</h2>
          </div>
          <div className="flex shrink-0 items-center gap-3">
            <Badge variant="outline" className="gap-1.5">
              <span className={`status-dot inline-block ${connected ? 'online' : 'offline'}`} />
              {connected ? 'Connected' : 'Not connected'}
            </Badge>
            {(onMoveUp || onMoveDown) && (
              <div className="flex items-center">
                <Button
                  variant="ghost"
                  size="icon-sm"
                  className={headerButton}
                  onClick={onMoveUp}
                  disabled={!onMoveUp}
                  aria-label="Move Sound + Light up"
                  title="Move up"
                >
                  <ChevronUp />
                </Button>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  className={headerButton}
                  onClick={onMoveDown}
                  disabled={!onMoveDown}
                  aria-label="Move Sound + Light down"
                  title="Move down"
                >
                  <ChevronDown />
                </Button>
              </div>
            )}
          </div>
        </div>
      </div>

      {/* A collapsed card renders nothing below its header */}
      {!collapsed && (
      <CardContent className="space-y-4 py-4">
        {(speaker.error || actionError) && (
          <Alert variant="destructive">
            <CircleAlert />
            <AlertDescription>
              {actionError ??
                `The bridge can’t accept the speaker: ${speaker.error}`}
            </AlertDescription>
          </Alert>
        )}

        {speaker.configured && !connected && !speaker.error && (
          <p className="text-sm text-muted-foreground">
            Waiting for the speaker. It connects to remote.nanit.com on port 443, so that name has to lead to this
            bridge. Power-cycling the speaker makes it connect again.
          </p>
        )}

        {connected && (
          <>
            {/* The master power: the light and the sound both depend on it */}
            <div className="space-y-2">
              <h3 className="flex items-center gap-1.5 font-semibold">
                <Power className="size-4" aria-hidden="true" />
                Power
              </h3>
              <Button
                variant={powerOn ? 'default' : 'outline'}
                className="w-full"
                disabled={disabled}
                aria-pressed={powerOn}
                onClick={() =>
                  run(powerOn ? 'power-off' : 'power-on', async () => {
                    const status = await api.setSpeakerPower(!powerOn)
                    // Off also stops a sound, which then winds down
                    if (powerOn && playing) startWindDown()
                    return status
                  })
                }
              >
                {busy === 'power-on' || busy === 'power-off' ? <Loader2 className="animate-spin" /> : <Power />}
                {speaker.power_on == null ? 'Power: unknown, tap to turn on' : powerOn ? 'Power on' : 'Power off'}
              </Button>
              <p className="text-xs text-muted-foreground">
                The master switch, the same as the speaker’s own power button and the Nanit app’s. The light and the
                sound only work while it is on; Play turns it on for you.
              </p>
            </div>

            {/* The light: its own on/off inside the power, as the app's "no color" */}
            <div className="space-y-2">
              <h3 className="flex items-center gap-1.5 font-semibold">
                <Lightbulb className="size-4" aria-hidden="true" />
                Light
              </h3>
              <Button
                variant={lightOn ? 'default' : 'outline'}
                className="w-full"
                disabled={disabled || powerOff}
                aria-pressed={lightOn}
                onClick={() => run('light', () => api.setSpeakerLight(!lightOn))}
              >
                {busy === 'light' ? <Loader2 className="animate-spin" /> : <Lightbulb />}
                {powerOff ? 'Light off (power is off)' : speaker.light_on == null ? 'Light: unknown, tap to turn on' : lightOn ? 'Light on' : 'Light off'}
              </Button>
              <p className="text-xs text-muted-foreground">
                Tap to turn the light {lightOn ? 'off' : 'on'}. This leaves the power and the sound as they are, and
                putting the light back uses its last color.
              </p>
              {/* Color: one bar per variable, each drawn as what it does and sent once,
                  on release. Hue and saturation are experimental. */}
              <div className="flex items-center justify-between gap-2 pt-2">
                <span className="text-sm font-medium">Color</span>
                <div className="flex items-center gap-2">
                  {/* Back to the default: the color, then the brightness (two settings, two messages) */}
                  <Button
                    type="button"
                    size="xs"
                    variant="outline"
                    disabled={disabled}
                    onClick={() =>
                      run('color', async () => {
                        await api.setSpeakerColor(DEFAULT_COLOR.hueDeg / 360, DEFAULT_COLOR.satPct / 100)
                        return api.setSpeakerBrightness(DEFAULT_COLOR.briPct / 100)
                      }).finally(() => {
                        setDragHue(undefined)
                        setDragSat(undefined)
                        setDragBrightness(undefined)
                      })
                    }
                  >
                    {busy === 'color' ? (
                      <Loader2 className="animate-spin" />
                    ) : (
                      <span
                        className="size-3 rounded-full border"
                        style={{ background: hsvToCss(DEFAULT_COLOR.hueDeg, DEFAULT_COLOR.satPct) }}
                        aria-hidden="true"
                      />
                    )}
                    Default
                  </Button>
                  <span
                    className="size-5 rounded-full border"
                    style={{ background: hsvToCss(hueDeg ?? 0, satPct ?? 0) }}
                    title="The light's color"
                    aria-hidden="true"
                  />
                </div>
              </div>
              <GradientSlider
                label="Hue"
                gradient={HUE_GRADIENT}
                min={0}
                max={360}
                value={hueDeg}
                display={hueDeg !== undefined ? `${hueDeg}°` : '--'}
                disabled={disabled}
                onChange={setDragHue}
                onCommit={(v) =>
                  run('color', () => api.setSpeakerColor(v / 360, (satPct ?? 100) / 100)).finally(() => {
                    setDragHue(undefined)
                    setDragSat(undefined)
                  })
                }
              />
              <GradientSlider
                label="Saturation"
                gradient={saturationGradient(hueDeg ?? 0)}
                min={0}
                max={100}
                value={satPct}
                display={satPct !== undefined ? `${satPct}%` : '--'}
                disabled={disabled}
                onChange={setDragSat}
                onCommit={(v) =>
                  run('color', () => api.setSpeakerColor((hueDeg ?? 0) / 360, v / 100)).finally(() => {
                    setDragHue(undefined)
                    setDragSat(undefined)
                  })
                }
              />
              <GradientSlider
                label="Brightness"
                gradient={brightnessGradient(hueDeg ?? 0, satPct ?? 0)}
                min={1}
                max={100}
                value={brightnessPct}
                display={brightnessPct !== undefined ? `${brightnessPct}%` : '--'}
                disabled={disabled}
                onChange={setDragBrightness}
                onCommit={(v) =>
                  run('brightness', () => api.setSpeakerBrightness(v / 100)).finally(() => setDragBrightness(undefined))
                }
              />
              <p className="text-xs text-muted-foreground">
                Each bar is drawn as what it does: hue along the rainbow, saturation from white to the color,
                brightness from dark to the color (the left end is the lowest brightness, not off). Brightness is
                confirmed. Hue and saturation are sent the way the speaker reports its color, which hasn’t been
                confirmed, so if the light doesn’t follow, say so.
              </p>
            </div>

            {/* Sound */}
            <div className="space-y-2">
              <div className="flex items-center justify-between">
                <h3 className="font-semibold">Sound</h3>
                <span className="text-xs text-muted-foreground">
                  {playing
                    ? `Playing ${playing}`
                    : windingDown
                      ? 'Stopping…'
                      : speaker.sound
                        ? `Selected: ${speaker.sound}`
                        : ''}
                </span>
              </div>
              <Select
                value={playing || selected}
                onValueChange={setSound}
                disabled={disabled || !!playing || windingDown || speaker.sounds.length === 0}
              >
                <SelectTrigger className="w-full" aria-label="Sound">
                  <SelectValue placeholder="No sounds reported" />
                </SelectTrigger>
                <SelectContent>
                  {speaker.sounds.map((name) => (
                    <SelectItem key={name} value={name}>
                      {name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {/* One button that shows whether a sound is on, as Power and Light do:
                  purple while it plays (tap to stop), outlined while it isn't (tap to play) */}
              {playing ? (
                <Button
                  variant="default"
                  className="w-full"
                  aria-pressed={true}
                  disabled={disabled}
                  onClick={() =>
                    run('stop', async () => {
                      const status = await api.stopSpeaker()
                      startWindDown()
                      return status
                    })
                  }
                >
                  {busy === 'stop' ? <Loader2 className="animate-spin" /> : <Square />}
                  Sound on · tap to stop
                </Button>
              ) : windingDown ? (
                // Told to stop, and the speaker is still winding the sound down:
                // solid grey, not the faded outline, so it reads as unavailable
                <Button variant="secondary" className="w-full text-muted-foreground disabled:opacity-100" disabled>
                  <Loader2 className="animate-spin" />
                  Stopping… {windDownLeft}s
                </Button>
              ) : (
                <Button
                  variant="outline"
                  className="w-full"
                  aria-pressed={false}
                  disabled={disabled || !selected}
                  onClick={() => {
                    if (!selected) return
                    // At the volume set below, or a quiet one if it isn't known
                    const pct = volumePct ?? Math.min(10, maxVolumePct)
                    run('play', () => api.playSpeakerSound(selected, pct / 100))
                  }}
                >
                  {busy === 'play' ? <Loader2 className="animate-spin" /> : <Play />}
                  Sound off · tap to play {selected ?? ''}
                </Button>
              )}
              <div className="flex items-center gap-3 pt-1">
                <Volume1 className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                <Slider
                  aria-label="Volume"
                  min={0}
                  max={maxVolumePct}
                  step={1}
                  value={volumePct !== undefined ? [volumePct] : [0]}
                  disabled={disabled || volumePct === undefined}
                  onValueChange={([v]) => setDragVolume(v)}
                  onValueCommit={([v]) =>
                    run('volume', () => api.setSpeakerVolume(v / 100)).finally(() => setDragVolume(undefined))
                  }
                />
                <span className="w-10 text-right text-xs tabular-nums text-muted-foreground">
                  {volumePct !== undefined ? `${volumePct}%` : '--'}
                </span>
              </div>
              <p className="text-xs text-muted-foreground">
                Play uses this volume, which is limited to {maxVolumePct}%. Stop picks the app’s “No sound”, which
                ends the sound and leaves the light as it is.
              </p>
            </div>

            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span>
                {speaker.updated_at ? `Last heard from it at ${new Date(speaker.updated_at * 1000).toLocaleTimeString()}` : ''}
              </span>
              <Button
                variant="ghost"
                size="sm"
                disabled={disabled}
                onClick={() => run('refresh', () => api.refreshSpeaker())}
              >
                {busy === 'refresh' ? <Loader2 className="animate-spin" /> : <RefreshCw />}
                Refresh
              </Button>
            </div>
          </>
        )}

        {/* Which speaker the bridge answers */}
        <div className="space-y-2 border-t pt-3">
          <div className="flex items-center justify-between">
            <h3 className="font-semibold">Connection</h3>
            {speaker.configured && (
              <Button variant="ghost" size="sm" onClick={() => setShowSettings((open) => !open)}>
                {settingsOpen ? 'Hide' : 'Change'}
              </Button>
            )}
          </div>
          {!settingsOpen && (
            <p className="text-sm text-muted-foreground">
              Answering speaker <span className="font-mono">{speaker.serial}</span>.
            </p>
          )}
          {settingsOpen && (
            <form onSubmit={saveSettings} className="space-y-3">
              <div className="space-y-1.5">
                <Label htmlFor="speaker-serial">Serial number</Label>
                <Input
                  id="speaker-serial"
                  className="font-mono"
                  placeholder="Serial number"
                  autoComplete="off"
                  spellCheck={false}
                  value={serial ?? speaker.serial}
                  onChange={(e) => setSerial(e.target.value)}
                />
                <p className="text-xs text-muted-foreground">The speaker connects to /speakers/&lt;serial&gt;/connect.</p>
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="speaker-token">Token</Label>
                <Input
                  id="speaker-token"
                  type="password"
                  autoComplete="new-password"
                  placeholder={speaker.token_set ? 'Set. Leave blank to keep it' : 'The speaker’s token'}
                  value={token}
                  onChange={(e) => setToken(e.target.value)}
                />
                <p className="text-xs text-muted-foreground">
                  The speaker sends this with its connection. It is saved on the bridge and never shown again.
                </p>
              </div>
              <div className="flex gap-2">
                <Button type="submit" disabled={busy !== null}>
                  {busy === 'settings' && <Loader2 className="animate-spin" />}
                  Save
                </Button>
                {speaker.configured && (
                  <Button
                    type="button"
                    variant="outline"
                    disabled={busy !== null}
                    onClick={() => {
                      if (!confirmForget) {
                        setConfirmForget(true)
                        return
                      }
                      setConfirmForget(false)
                      run('forget', () => api.forgetSpeaker())
                    }}
                    onBlur={() => setConfirmForget(false)}
                  >
                    {confirmForget ? 'Click again to forget it' : 'Forget this speaker'}
                  </Button>
                )}
              </div>
            </form>
          )}
        </div>
      </CardContent>
      )}
    </Card>
  )
}
