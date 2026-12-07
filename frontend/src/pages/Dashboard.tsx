import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router'
import useSWR from 'swr'
import MainLayout from '@/components/layout/MainLayout'
import BabyCard from '@/components/baby/BabyCard'
import SpeakerPanel from '@/components/speaker/SpeakerPanel'
import DashboardLogin from '@/components/DashboardLogin'
import { Card, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import LoadingSpinner from '@/components/ui/LoadingSpinner'
import ErrorMessage from '@/components/ui/ErrorMessage'
import { api } from '@/lib/api'
import { useStatus } from '@/hooks/useStatus'
import { useSpeaker } from '@/hooks/useSpeaker'
import { SPEAKER_ID, isWorking, useCameraLayout } from '@/hooks/useCameraLayout'
import type { AuthStatusResponse, WebAuthStatusResponse } from '@/types/api'

export default function Dashboard() {
  const navigate = useNavigate()
  const [password, setPassword] = useState('')
  const [loginError, setLoginError] = useState('')
  const [isLoggingIn, setIsLoggingIn] = useState(false)
  
  // Check web authentication status first
  const { data: webAuthStatus, mutate: mutateWebAuth } = useSWR<WebAuthStatusResponse>(
    '/webauth/status',
    () => api.getWebAuthStatus(),
    {
      revalidateOnFocus: false,
      revalidateOnReconnect: false,
    }
  )

  // Check Nanit authentication status (only if web auth passes)
  const { data: authStatus } = useSWR<AuthStatusResponse>(
    webAuthStatus?.authenticated ? '/auth/status' : null,
    () => api.getAuthStatus(),
    {
      revalidateOnFocus: false,
      revalidateOnReconnect: false,
    }
  )

  // Only fetch baby data if both authentications pass
  const { babies, isLoading, isError } = useStatus(
    webAuthStatus?.authenticated && authStatus?.authenticated
  )
  const { arrange, isCollapsed, toggleCollapsed, moveItem } = useCameraLayout()
  // The Sound + Light is an item in the same list, when the bridge has a speaker
  const { speaker } = useSpeaker()

  // Password protection is on and this browser isn't signed in. Signing in
  // refetches webAuthStatus, which hides the form again.
  const showPasswordLogin = !!webAuthStatus?.password_protection_enabled && !webAuthStatus.authenticated

  useEffect(() => {
    // If web auth passes but Nanit auth fails, redirect to setup
    if (webAuthStatus?.authenticated && authStatus && !authStatus.authenticated) {
      navigate('/setup')
    }
  }, [webAuthStatus, authStatus, navigate])

  const handlePasswordLogin = async (e: React.FormEvent) => {
    e.preventDefault()
    setIsLoggingIn(true)
    setLoginError('')

    try {
      await api.loginWeb(password)
      await mutateWebAuth() // Refresh auth status, which hides the form
      setPassword('')
    } catch (error: any) {
      setLoginError(error.message || 'Login failed')
    } finally {
      setIsLoggingIn(false)
    }
  }

  // Show password login screen if required
  if (showPasswordLogin) {
    return (
      <DashboardLogin
        purpose="the dashboard"
        password={password}
        onPasswordChange={setPassword}
        error={loginError}
        isLoggingIn={isLoggingIn}
        onSubmit={handlePasswordLogin}
        sso={webAuthStatus?.sso_enabled}
        passwordSet={webAuthStatus?.password_set}
      />
    )
  }

  if (isLoading) {
    return (
      <MainLayout>
        <div className="flex items-center justify-center min-h-64">
          <LoadingSpinner size="lg" />
        </div>
      </MainLayout>
    )
  }

  if (isError) {
    return (
      <MainLayout>
        <ErrorMessage 
          title="Connection Error"
          message="Unable to connect to the Nanit bridge. Please check your connection."
        />
      </MainLayout>
    )
  }

  if (babies.length === 0) {
    return (
      <MainLayout>
        <div className="space-y-8">
        <div className="text-center py-12">
          <Card className="max-w-md mx-auto">
            <CardHeader>
              <CardTitle className="text-xl">No babies configured</CardTitle>
              <CardDescription>
                Make sure you have authenticated and configured your Nanit account.
              </CardDescription>
            </CardHeader>
          </Card>
        </div>
        {/* The speaker doesn't use that account, so it works without cameras */}
        <SpeakerPanel />
        </div>
      </MainLayout>
    )
  }

  // Everything shown, top to bottom: the cameras, and the Sound + Light
  // wherever it was put
  const shown = arrange(babies, !!speaker?.enabled)
  const babyByUid = new Map(babies.map((baby) => [baby.uid, baby]))
  // Cameras that are off stay below working ones, so they only trade places
  // among themselves; the Sound + Light can go anywhere
  const canSwap = (a: number, b: number) => {
    if (a < 0 || b >= shown.length) return false
    const first = babyByUid.get(shown[a])
    const second = babyByUid.get(shown[b])
    return !first || !second || isWorking(first) === isWorking(second)
  }
  const moves = (index: number, id: string) => ({
    onMoveUp: canSwap(index - 1, index) ? () => moveItem(shown, id, -1) : undefined,
    onMoveDown: canSwap(index, index + 1) ? () => moveItem(shown, id, 1) : undefined,
  })

  return (
    <MainLayout>
      <div className="space-y-8">
        {shown.map((id, index) => {
          const baby = babyByUid.get(id)
          return id === SPEAKER_ID || !baby ? (
            <SpeakerPanel
              key={SPEAKER_ID}
              collapsed={isCollapsed(SPEAKER_ID)}
              onToggleCollapsed={() => toggleCollapsed(SPEAKER_ID)}
              {...moves(index, SPEAKER_ID)}
            />
          ) : (
            <BabyCard
              key={baby.uid}
              baby={baby}
              collapsed={isCollapsed(baby.uid)}
              onToggleCollapsed={() => toggleCollapsed(baby.uid)}
              {...moves(index, baby.uid)}
            />
          )
        })}
      </div>
    </MainLayout>
  )
}
