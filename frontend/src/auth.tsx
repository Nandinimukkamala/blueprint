import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from 'react-router-dom'
import { api, loadToken, setToken, setUnauthorizedHandler } from './api/client'

interface AuthState {
  signedIn: boolean
  signIn: (mode: 'login' | 'register', email: string, password: string) => Promise<void>
  signOut: () => void
}
const Ctx = createContext<AuthState | null>(null)

export function AuthProvider({ children }: { children: ReactNode }) {
  const [signedIn, setSignedIn] = useState(() => !!loadToken())
  const qc = useQueryClient()
  const nav = useNavigate()

  const signOut = useCallback(() => {
    setToken(null)
    setSignedIn(false)
    qc.clear()
    nav('/login')
  }, [qc, nav])

  // any 401 from the API sends the user back to login
  useEffect(() => setUnauthorizedHandler(signOut), [signOut])

  const signIn = useCallback(async (mode: 'login' | 'register', email: string, password: string) => {
    const r = mode === 'login' ? await api.login(email, password) : await api.register(email, password)
    setToken(r.token)
    setSignedIn(true)
  }, [])

  const value = useMemo(() => ({ signedIn, signIn, signOut }), [signedIn, signIn, signOut])
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>
}

export function useAuth(): AuthState {
  const v = useContext(Ctx)
  if (!v) throw new Error('useAuth outside AuthProvider')
  return v
}
