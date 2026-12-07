import { useState } from 'react';
import { Check, Copy, House, Radio } from 'lucide-react';
import StreamingLinks from '@/components/baby/StreamingLinks';
import CameraBox from '@/components/CameraBox';
import StatusLabel, { DOT } from '@/components/StatusLabel';
import type { Baby, StreamingInfoResponse } from '@/types/api';
import { copyToClipboard, streamStatus } from '@/lib/utils';
import { maskKey, useKeyRevealed } from '@/lib/keyReveal';
import { Button } from '@/components/ui/button';
import { api } from '@/lib/api';
import { useStreamingInfo } from '@/hooks/useStreamingInfo';
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert';
import StreamKey from './StreamKey';
import StreamSource from './StreamSource';

interface StreamingSettingsProps {
  babies: Baby[];
}

export default function StreamingSettings({ babies }: StreamingSettingsProps) {
  const { streamingInfo } = useStreamingInfo();
  const password = streamingInfo?.password;
  if (babies.length === 0) {
    return (
      <div className="rounded-md border border-dashed py-8 text-center text-muted-foreground">
        No devices found. Please ensure your Nanit account is authenticated and devices are connected.
      </div>
    );
  }

  return (
    <div className="space-y-4">
      <Alert variant="info">
        <Radio />
        <AlertTitle>Streaming overview</AlertTitle>
        <AlertDescription>
          <ul className="list-disc space-y-0.5 pl-4">
            <li><strong>RTSP:</strong> best for Home Assistant, Frigate, go2rtc and other camera software</li>
            <li><strong>RTMP:</strong> for OBS, VLC and other RTMP players</li>
            <li><strong>HLS:</strong> the dashboard&apos;s fallback, a few seconds behind; it needs a browser signed in to this dashboard</li>
            <li>Start video streaming on the device before using these URLs</li>
          </ul>
        </AlertDescription>
      </Alert>

      {/* A viewer's video comes from the stream server set here */}
      {streamingInfo?.role === 'viewer' && <StreamSource />}

      <StreamKey password={streamingInfo?.password} />

      {babies.map((baby) => {
        const { streaming, label } = streamStatus(baby);
        return (
          <CameraBox
            key={baby.uid}
            baby={baby}
            flush
            status={<StatusLabel dot={streaming ? DOT.good : DOT.idle}>{label}</StatusLabel>}
          >
            <StreamingLinks baby={baby} />
          </CameraBox>
        );
      })}

      <Alert variant="success">
        <House />
        <AlertTitle>Home Assistant integration</AlertTitle>
        <AlertDescription className="space-y-2">
          <p>
            In Home Assistant, add a <strong>Generic Camera</strong> (Settings → Devices &amp; services → Add
            integration) for each camera:
          </p>
          <ul className="list-disc space-y-0.5 pl-4">
            <li><strong>Still image URL:</strong> the bridge&apos;s picture of the camera, quicker than Home Assistant taking one from the stream:</li>
          </ul>
          <HAExample config={api.getSnapshotUrl(babies[0].uid)} streamingInfo={streamingInfo} />
          <ul className="list-disc space-y-0.5 pl-4">
            <li><strong>Stream source URL:</strong> the camera&apos;s RTSP address:</li>
          </ul>
          <HAExample config={withoutCredentials(api.getRTSPUrl(babies[0].uid, streamingInfo))} streamingInfo={streamingInfo} />
          <ul className="list-disc space-y-0.5 pl-4">
            <li><strong>RTSP transport protocol:</strong> TCP, the only one the bridge serves</li>
            <li><strong>Authentication:</strong> basic</li>
            {password?.enabled && password.key ? (
              <>
                <li><strong>Username:</strong> <code>{password.user}</code></li>
                <li><strong>Password:</strong> the stream key:</li>
              </>
            ) : (
              <li><strong>Username and Password:</strong> leave empty while the stream password is off</li>
            )}
          </ul>
          {password?.enabled && password.key && <HAExample config={password.key} streamingInfo={streamingInfo} />}
          <p className="text-xs">
            Home Assistant sends the user name and password with both addresses, so the key stays in one place: a
            new key means changing only the Password. Home Assistant must reach the still image address; with a
            dashboard password or SSO on, turn on the stream password, whose key opens the picture, and behind a
            sign-in proxy let <code>/api/snapshot/</code> through.
          </p>
          <p className="text-xs">
            These are the first camera&apos;s addresses; each camera has its own (its Streaming Links include the
            key, for players such as VLC). The RTSP host comes from NANIT_RTMP_ADDR, and RTSP listens on port 8554
            unless NANIT_RTSP_ADDR says otherwise.
          </p>
        </AlertDescription>
      </Alert>
    </div>
  );
}

// rtsp://user:key@host/... without the user and key, which Home Assistant
// keeps in its own fields
const withoutCredentials = (url: string) => url.replace(/^(\w+:\/\/)[^@/]*@/, '$1');

// A value to paste into Home Assistant, with the stream password's key
// masked unless it's shown; Copy gives the real one
function HAExample({ config, streamingInfo }: { config: string; streamingInfo: StreamingInfoResponse | undefined }) {
  const showKey = useKeyRevealed();
  const [copied, setCopied] = useState(false);
  const key = streamingInfo?.password?.enabled ? streamingInfo.password.key : undefined;

  const copy = async () => {
    if (await copyToClipboard(config)) {
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    }
  };

  return (
    <div className="relative">
      <pre className="rounded-md border bg-muted p-3 pr-12 font-mono text-xs break-all whitespace-pre-wrap text-foreground">
        {maskKey(config, key, showKey)}
      </pre>
      <Button
        size="icon-sm"
        variant={copied ? 'success' : 'outline'}
        onClick={copy}
        title="Copy"
        aria-label="Copy"
        className="absolute right-2 top-2"
      >
        {copied ? <Check /> : <Copy />}
      </Button>
    </div>
  );
}
