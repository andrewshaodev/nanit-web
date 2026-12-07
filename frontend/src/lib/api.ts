import type {
  StatusResponse,
  SoundStatus,
  SpeakerStatus,
  SpeakerSettingsRequest,
  SpeakerRoutines,
  SpeakerRoutine,
  DeviceInfoResponse,
  SensorDataResponse,
  // EventsDataResponse,  // Disabled motion/sound activity
  HistorySummary,
  CriesResponse,
  DayNightAnalytics,
  ControlRequest,
  ControlResponse,
  LoginRequest,
  LoginResponse,
  Verify2FARequest,
  Verify2FAResponse,
  AuthStatusResponse,
  AuthResetResponse,
  StreamStartRequest,
  StreamStartResponse,
  StreamStatusResponse,
  StreamingInfoResponse,
  StreamPasswordInfo,
  StreamSourceRequest,
  StreamSourceResponse,
  WebAuthStatusResponse,
  WebAuthResponse,
  HealthResponse,
  LivenessResponse,
  SSOSettingsRequest,
  SSOSettingsResponse,
} from '@/types/api'

// In production, API calls go directly to the same host since Go serves the frontend
const API_BASE = '';

class ApiClient {
  // GET /health, outside /api: the bridge's liveness, and its build
  async getLiveness(): Promise<LivenessResponse> {
    const response = await fetch(`${API_BASE}/health`);
    if (!response.ok) throw new Error(`API Error: ${response.status}`);
    return response.json();
  }

  private async request<T>(
    endpoint: string,
    options: RequestInit = {}
  ): Promise<T> {
    const url = `${API_BASE}/api${endpoint}`;
    
    const response = await fetch(url, {
      credentials: 'include', // Include cookies for authentication
      headers: {
        'Content-Type': 'application/json',
        ...options.headers,
      },
      ...options,
    });

    if (!response.ok) {
      // Use the server's reason when it sent one as JSON, e.g. Nanit
      // rejecting a sign-in code
      const body = await response.json().catch(() => null);
      const reason = body?.message || body?.error;
      throw new Error(reason || `API Error: ${response.status} ${response.statusText}`);
    }

    return response.json();
  }

  // Status and Baby Data
  async getStatus(): Promise<StatusResponse> {
    return this.request<StatusResponse>('/status');
  }

  async getDeviceInfo(babyUid: string): Promise<DeviceInfoResponse> {
    return this.request<DeviceInfoResponse>(`/device-info/${babyUid}`);
  }

  // Historical Data
  async getSensorData(
    babyUid: string,
    startTime: number,
    endTime: number,
    limit = 500
  ): Promise<SensorDataResponse> {
    const params = new URLSearchParams({
      start: startTime.toString(),
      end: endTime.toString(),
      limit: limit.toString(),
    });
    return this.request<SensorDataResponse>(`/history/sensor/${babyUid}?${params}`);
  }

  // Motion/Sound Events API - DISABLED
  // async getEventsData(
  //   babyUid: string,
  //   startTime: number,
  //   endTime: number,
  //   eventType?: string,
  //   limit = 200
  // ): Promise<EventsDataResponse> {
  //   const params = new URLSearchParams({
  //     start: startTime.toString(),
  //     end: endTime.toString(),
  //     limit: limit.toString(),
  //   });
  //   
  //   if (eventType) {
  //     params.append('type', eventType);
  //   }
  //   
  //   return this.request<EventsDataResponse>(`/history/events/${babyUid}?${params}`);
  // }

  async getHistorySummary(
    babyUid: string,
    startTime: number,
    endTime: number
  ): Promise<HistorySummary> {
    const params = new URLSearchParams({
      start: startTime.toString(),
      end: endTime.toString(),
    });
    return this.request<HistorySummary>(`/history/summary/${babyUid}?${params}`);
  }

  async getDayNightAnalytics(
    babyUid: string,
    startTime: number,
    endTime: number
  ): Promise<DayNightAnalytics> {
    const params = new URLSearchParams({
      start: startTime.toString(),
      end: endTime.toString(),
    });
    const response = await this.request<{day_night: DayNightAnalytics}>(`/history/day-night/${babyUid}?${params}`);
    return response.day_night;
  }

  async resetHistoricalData(babyUid: string): Promise<{ success: boolean; deleted_count: number }> {
    return this.request(`/history/reset/${babyUid}`, {
      method: 'DELETE',
    });
  }

  // Control Commands
  async toggleNightLight(babyUid: string): Promise<ControlResponse> {
    const payload: ControlRequest = {
      baby_uid: babyUid,
      action: 'toggle',
    };
    return this.request<ControlResponse>('/control/night-light', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  }

  async toggleStandby(babyUid: string): Promise<ControlResponse> {
    const payload: ControlRequest = {
      baby_uid: babyUid,
      action: 'toggle',
    };
    return this.request<ControlResponse>('/control/standby', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  }

  // Authentication
  async login(email: string, password: string): Promise<LoginResponse> {
    const payload: LoginRequest = { email, password };
    return this.request<LoginResponse>('/auth/login', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  }

  async verify2FA(
    email: string,
    password: string,
    mfaToken: any,
    mfaCode: string,
    channel?: string
  ): Promise<Verify2FAResponse> {
    const payload: Verify2FARequest = {
      email,
      password,
      mfa_token: mfaToken,
      mfa_code: mfaCode,
      // The backend takes an empty channel as email
      channel: channel ?? '',
    };
    return this.request<Verify2FAResponse>('/auth/verify-2fa', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  }

  async getAuthStatus(): Promise<AuthStatusResponse> {
    return this.request<AuthStatusResponse>('/auth/status');
  }

  async resetAuth(): Promise<AuthResetResponse> {
    return this.request<AuthResetResponse>('/auth/reset', {
      method: 'DELETE',
    });
  }

  // Streaming
  async startStream(babyUid: string): Promise<StreamStartResponse> {
    const payload: StreamStartRequest = { baby_uid: babyUid };
    return this.request<StreamStartResponse>('/stream/start/', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  }

  async stopStream(babyUid: string): Promise<{ success: boolean; message: string }> {
    const payload = { baby_uid: babyUid };
    return this.request('/stream/stop/', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  }

  async getStreamStatus(babyUid: string): Promise<StreamStatusResponse> {
    return this.request<StreamStatusResponse>(`/stream/status/${babyUid}`);
  }

  // Health
  async getHealth(babyUid: string): Promise<HealthResponse> {
    return this.request<HealthResponse>(`/health/${babyUid}`);
  }

  // Streaming endpoint information
  async getStreamingInfo(): Promise<StreamingInfoResponse> {
    return this.request<StreamingInfoResponse>('/streaming/info');
  }

  // The password on the RTSP and RTMP outputs. Turning it on the first time
  // makes a key.
  async setStreamPassword(enabled: boolean): Promise<StreamPasswordInfo> {
    return this.request<StreamPasswordInfo>('/streaming/password', {
      method: 'PUT',
      body: JSON.stringify({ enabled }),
    });
  }

  // A viewer's stream server, and how each camera's video from it is going
  async getStreamSource(): Promise<StreamSourceResponse> {
    return this.request<StreamSourceResponse>('/streaming/source');
  }

  async setStreamSource(source: StreamSourceRequest): Promise<StreamSourceResponse> {
    return this.request<StreamSourceResponse>('/streaming/source', {
      method: 'PUT',
      body: JSON.stringify(source),
    });
  }

  async regenerateStreamPassword(): Promise<StreamPasswordInfo> {
    return this.request<StreamPasswordInfo>('/streaming/password/regenerate', { method: 'POST' });
  }

  // Utility methods

  // The RTMP server listens on NANIT_RTMP_ADDR, which is usually a different
  // host and port than the dashboard is served from, so the URL has to come
  // from the server (see getStreamingInfo) rather than the browser location.
  // The fallback is only a best guess for when that call has not resolved.
  getRTMPUrl(babyUid: string, streamingInfo?: StreamingInfoResponse): string {
    const template = streamingInfo?.rtmp?.url_template;
    if (template) {
      return template.replace('{baby_uid}', babyUid);
    }

    const host = typeof window !== 'undefined' ? window.location.hostname : 'localhost';
    return `rtmp://${host}:1935/local/${babyUid}`;
  }

  // The RTSP output, for camera software. Without an address from the
  // server (no NANIT_RTMP_ADDR to take the host from), the dashboard's own
  // host and the default port are the best guess.
  getRTSPUrl(babyUid: string, streamingInfo?: StreamingInfoResponse): string {
    const template = streamingInfo?.rtsp?.url_template;
    if (template) {
      return template.replace('{baby_uid}', babyUid);
    }
    const host = typeof window !== 'undefined' ? window.location.hostname : 'localhost';
    const password = streamingInfo?.password;
    const credentials = password?.enabled && password.key ? `${password.user}:${password.key}@` : '';
    return `rtsp://${credentials}${host}:8554/local/${babyUid}`;
  }

  // A still picture, for Home Assistant's Still image URL. The stream
  // password's key opens it, as basic auth's password or ?key=.
  getSnapshotUrl(babyUid: string): string {
    const origin = typeof window !== 'undefined' ? window.location.origin : 'http://localhost:8080';
    return `${origin}/api/snapshot/${babyUid}`;
  }

  getHLSUrl(babyUid: string): string {
    // Same origin as the page, so it keeps working over HTTPS behind a reverse
    // proxy (a hardcoded http:// URL is blocked there as mixed content)
    const origin = typeof window !== 'undefined' ? window.location.origin : 'http://localhost:8080';
    return `${origin}/api/stream/hls/${babyUid}/playlist.m3u8`;
  }

  // The camera's built-in sounds. Every call reaches the camera; nothing plays
  // unless play() is called.
  // Crying spells Frigate heard between start and end (Unix seconds)
  async getCries(babyUid: string, start: number, end: number): Promise<CriesResponse> {
    const params = new URLSearchParams({ start: String(start), end: String(end) });
    return this.request<CriesResponse>(`/cries/${babyUid}?${params}`);
  }

  // A spell's recording, as an HLS playlist. until (Unix seconds) is where a
  // spell still going stops; an ended one runs to its end.
  cryRecordingUrl(babyUid: string, reviewId: string, until: number): string {
    return `${API_BASE}/api/cries/${babyUid}/${encodeURIComponent(reviewId)}/vod/${Math.floor(until)}/index.m3u8`;
  }

  async getSound(babyUid: string): Promise<SoundStatus> {
    return this.request<SoundStatus>(`/sound/${babyUid}`);
  }

  // durationSeconds: -1 (or 0) keeps playing until stopped
  async playSound(babyUid: string, track: string, durationSeconds: number): Promise<SoundStatus> {
    return this.request<SoundStatus>(`/sound/${babyUid}/play`, {
      method: 'POST',
      body: JSON.stringify({ track, duration_seconds: durationSeconds }),
    });
  }

  async stopSound(babyUid: string): Promise<SoundStatus> {
    return this.request<SoundStatus>(`/sound/${babyUid}/stop`, { method: 'POST' });
  }

  async setVolume(babyUid: string, volume: number): Promise<SoundStatus> {
    return this.request<SoundStatus>(`/sound/${babyUid}/volume`, {
      method: 'POST',
      body: JSON.stringify({ volume }),
    });
  }

  // The Nanit Sound + Light. Each action answers with the speaker's status.
  async getSpeaker(): Promise<SpeakerStatus> {
    return this.request<SpeakerStatus>('/speaker');
  }

  // Asks the speaker for its state now
  async refreshSpeaker(): Promise<SpeakerStatus> {
    return this.request<SpeakerStatus>('/speaker/refresh', { method: 'POST' });
  }

  // volume: 0 up to the status's max_volume
  async setSpeakerVolume(volume: number): Promise<SpeakerStatus> {
    return this.request<SpeakerStatus>('/speaker/volume', {
      method: 'POST',
      body: JSON.stringify({ volume }),
    });
  }

  // The light's color as a hue and a saturation, each 0 to 1. Experimental:
  // the speaker reports its color this way, but the command is unconfirmed.
  async setSpeakerColor(hue: number, saturation: number): Promise<SpeakerStatus> {
    return this.request<SpeakerStatus>('/speaker/color', {
      method: 'POST',
      body: JSON.stringify({ hue, saturation }),
    });
  }

  // brightness: 0.01 to 1
  async setSpeakerBrightness(brightness: number): Promise<SpeakerStatus> {
    return this.request<SpeakerStatus>('/speaker/brightness', {
      method: 'POST',
      body: JSON.stringify({ brightness }),
    });
  }

  // The light's own on/off, as the app's "no color" and color picker do:
  // the master power and the sound are left alone
  async setSpeakerLight(on: boolean): Promise<SpeakerStatus> {
    return this.request<SpeakerStatus>('/speaker/light', {
      method: 'POST',
      body: JSON.stringify({ on }),
    });
  }

  // The on/off the Nanit app's power button sends
  async setSpeakerPower(on: boolean): Promise<SpeakerStatus> {
    return this.request<SpeakerStatus>('/speaker/power', {
      method: 'POST',
      body: JSON.stringify({ on }),
    });
  }

  // One of the speaker's own sounds, at a volume up to max_volume
  async playSpeakerSound(name: string, volume: number): Promise<SpeakerStatus> {
    return this.request<SpeakerStatus>('/speaker/play', {
      method: 'POST',
      body: JSON.stringify({ name, volume }),
    });
  }

  // Stops the sound that is playing, as the Nanit app's "No sound" does: the
  // light stays as it is.
  async stopSpeaker(): Promise<SpeakerStatus> {
    return this.request<SpeakerStatus>('/speaker/stop', { method: 'POST' });
  }

  // Which speaker the bridge answers. Leave a field out to keep it; the
  // token goes in and never comes back.
  async saveSpeakerSettings(settings: SpeakerSettingsRequest): Promise<SpeakerStatus> {
    return this.request<SpeakerStatus>('/speaker/settings', {
      method: 'PUT',
      body: JSON.stringify(settings),
    });
  }

  async forgetSpeaker(): Promise<SpeakerStatus> {
    return this.request<SpeakerStatus>('/speaker/settings', { method: 'DELETE' });
  }

  // The speaker's own routines: it runs them by itself, on schedule
  async getSpeakerRoutines(): Promise<SpeakerRoutines> {
    return this.request<SpeakerRoutines>('/speaker/routines');
  }

  // Creates a routine (id null) or replaces the one with that id
  async saveSpeakerRoutine(routine: SpeakerRoutine): Promise<SpeakerRoutines> {
    return this.request<SpeakerRoutines>('/speaker/routines', {
      method: 'PUT',
      body: JSON.stringify(routine),
    });
  }

  async deleteSpeakerRoutine(id: number): Promise<SpeakerRoutines> {
    return this.request<SpeakerRoutines>(`/speaker/routines/${id}`, { method: 'DELETE' });
  }

  // Web Authentication
  async getWebAuthStatus(): Promise<WebAuthStatusResponse> {
    return this.request<WebAuthStatusResponse>('/webauth/status');
  }

  async loginWeb(password: string): Promise<WebAuthResponse> {
    return this.request<WebAuthResponse>('/webauth/login', {
      method: 'POST',
      body: JSON.stringify({ password }),
    });
  }

  // Sign-in with SSO: the settings, a new draft, and turning it off
  async getSSOSettings(): Promise<SSOSettingsResponse> {
    return this.request<SSOSettingsResponse>('/settings/sso');
  }

  async saveSSOSettings(settings: SSOSettingsRequest): Promise<SSOSettingsResponse> {
    return this.request<SSOSettingsResponse>('/settings/sso', {
      method: 'PUT',
      body: JSON.stringify(settings),
    });
  }

  async disableSSO(): Promise<SSOSettingsResponse> {
    return this.request<SSOSettingsResponse>('/settings/sso', { method: 'DELETE' });
  }

  // Where the browser goes for a test sign-in with the draft, which turns
  // it on if it works
  ssoTestUrl(): string {
    return `${API_BASE}/api/settings/sso/test`;
  }

  async logoutWeb(): Promise<WebAuthResponse> {
    return this.request<WebAuthResponse>('/webauth/logout', {
      method: 'POST',
    });
  }

  async setWebPassword(password: string): Promise<WebAuthResponse> {
    return this.request<WebAuthResponse>('/webauth/set-password', {
      method: 'POST',
      body: JSON.stringify({ password }),
    });
  }

  async changeWebPassword(currentPassword: string, newPassword: string): Promise<WebAuthResponse> {
    return this.request<WebAuthResponse>('/webauth/change-password', {
      method: 'POST',
      body: JSON.stringify({ 
        current_password: currentPassword,
        new_password: newPassword 
      }),
    });
  }

  async removeWebPassword(password: string): Promise<WebAuthResponse> {
    return this.request<WebAuthResponse>('/webauth/remove-password', {
      method: 'POST',
      body: JSON.stringify({ password }),
    });
  }
}

export const api = new ApiClient();
export default api;