import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { vi } from 'vitest'

const signIn = vi.fn().mockResolvedValue(undefined)
vi.mock('../auth', () => ({ useAuth: () => ({ signIn }) }))
import { Login } from './Login'

function at(state: unknown) {
  render(
    <MemoryRouter initialEntries={[{ pathname: '/login', state }]}>
      <Routes><Route path="/login" element={<Login />} /><Route path="*" element={<p>landed</p>} /><Route path="/projects/p1" element={<p>project page</p>} /></Routes>
    </MemoryRouter>,
  )
}
async function submit() {
  await userEvent.type(screen.getByLabelText('Email'), 'a@example.com')
  await userEvent.type(screen.getByLabelText('Password'), 'correct-horse')
  await userEvent.click(screen.getByRole('button', { name: 'Sign in' }))
}

describe('Login returns to the link that needed it', () => {
  it('goes back to the saved path', async () => { at({ from: '/projects/p1?role=A' }); await submit(); await waitFor(() => expect(screen.getByText('project page')).toBeInTheDocument()) })
  it('ignores an off-site target', async () => { at({ from: '//evil.example/x' }); await submit(); await waitFor(() => expect(screen.getByText('landed')).toBeInTheDocument()) })
})
