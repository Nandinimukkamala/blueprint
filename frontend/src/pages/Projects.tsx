import { useState, type FormEvent } from 'react'
import { Link } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { keys, useProjects } from '../hooks/queries'
import { Empty, ErrorBox, Loading } from '../components/States'

export function Projects() {
  const q = useProjects()
  const qc = useQueryClient()
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const create = useMutation({
    mutationFn: () => api.createProject(name.trim(), description.trim()),
    onSuccess: () => { setName(''); setDescription(''); void qc.invalidateQueries({ queryKey: keys.projects }) },
  })
  const del = useMutation({
    mutationFn: (id: string) => api.deleteProject(id),
    onSuccess: () => void qc.invalidateQueries({ queryKey: keys.projects }),
  })

  const submit = (e: FormEvent) => { e.preventDefault(); create.mutate() }

  return (
    <main>
      <h1>Projects</h1>
      <form onSubmit={submit} className="card">
        <label htmlFor="pname">Project name</label>
        <input id="pname" required maxLength={200} value={name} onChange={(e) => setName(e.target.value)} />
        <label htmlFor="pdesc">Description (optional)</label>
        <textarea id="pdesc" maxLength={5000} rows={2} value={description} onChange={(e) => setDescription(e.target.value)} />
        {create.error && <ErrorBox error={create.error} />}
        <button type="submit" disabled={create.isPending || !name.trim()}>Create project</button>
      </form>
      {q.isLoading && <Loading what="Loading projects" />}
      {q.error && <ErrorBox error={q.error} />}
      {q.data && q.data.length === 0 && <Empty>No projects yet. Create one above, then upload your documents.</Empty>}
      {del.error && <ErrorBox error={del.error} />}
      <ul className="list">
        {q.data?.map((p) => (
          <li key={p.id} className="row between">
            <div>
              <Link to={`/projects/${p.id}`}>{p.name}</Link>
              {p.description && <div className="muted small">{p.description}</div>}
            </div>
            <button disabled={del.isPending} onClick={() => { if (confirm(`Delete “${p.name}” and all its documents and results?`)) del.mutate(p.id) }}>Delete</button>
          </li>
        ))}
      </ul>
    </main>
  )
}
