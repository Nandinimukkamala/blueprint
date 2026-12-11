import { Navigate, Route, Routes, useLocation } from 'react-router-dom'
import { useEffect, useState, type ReactNode } from 'react'
import { applyTheme, initialTheme, type Theme } from './design/theme'
import { useAuth } from './auth'
import { EvidenceProvider } from './components/EvidenceDrawer'
import { Login } from './pages/Login'
import { Projects } from './pages/Projects'
import { ProjectDetail } from './pages/ProjectDetail'

function Private({ children }: { children: ReactNode }) {
  const { signedIn, signOut } = useAuth()
  const [theme, setTheme] = useState<Theme>(initialTheme)
  useEffect(() => applyTheme(theme), [theme])
  const loc = useLocation()
  if (!signedIn) return <Navigate to="/login" replace state={{ from: loc.pathname + loc.search }} /> // sign-in returns to the same view
  return (
    <EvidenceProvider>
      <header className="top"><strong>Blueprint</strong><span className="row"><button aria-pressed={theme === 'dark'} onClick={() => setTheme(theme === 'dark' ? 'light' : 'dark')}>Dark mode</button><button onClick={signOut}>Sign out</button></span></header>
      {children}
    </EvidenceProvider>
  )
}

export function App() {
  return (
    <Routes>
      <Route path="/login" element={<Login />} />
      <Route path="/" element={<Private><Projects /></Private>} />
      <Route path="/projects/:id" element={<Private><ProjectDetail /></Private>} />
      <Route path="/projects/:id/workspace" element={<Private><ProjectDetail /></Private>} />
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  )
}
