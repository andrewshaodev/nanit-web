import { Slider } from '@/components/ui/slider'

interface Props {
  label: string
  // The CSS background drawn behind the track: what the bar does, end to end
  gradient: string
  min: number
  max: number
  // Undefined until the speaker has reported it
  value: number | undefined
  // What is shown at the right, such as "39°" or "15%"
  display: string
  disabled?: boolean
  // While the thumb is dragged
  onChange: (value: number) => void
  // When it is let go: the value to send, once
  onCommit: (value: number) => void
}

// A slider whose bar is drawn as what it controls (the rainbow for hue, white
// to the color for saturation, dark to the color for brightness). The track
// itself is made transparent so the gradient behind it shows.
export default function GradientSlider({ label, gradient, min, max, value, display, disabled, onChange, onCommit }: Props) {
  const off = disabled || value === undefined
  return (
    <div className="flex items-center gap-3">
      <span className="w-20 shrink-0 text-xs text-muted-foreground">{label}</span>
      <div className={`relative flex flex-1 items-center ${off ? 'opacity-50' : ''}`}>
        <div className="absolute inset-x-0 h-2.5 rounded-full border" style={{ background: gradient }} aria-hidden="true" />
        <Slider
          aria-label={label}
          className="[&_[data-slot=slider-track]]:bg-transparent [&_[data-slot=slider-range]]:bg-transparent"
          min={min}
          max={max}
          step={1}
          value={[value ?? min]}
          disabled={off}
          onValueChange={([v]) => onChange(v)}
          onValueCommit={([v]) => onCommit(v)}
        />
      </div>
      <span className="w-10 shrink-0 text-right text-xs tabular-nums text-muted-foreground">{display}</span>
    </div>
  )
}
