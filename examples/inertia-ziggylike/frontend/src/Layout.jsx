import { Link } from '@inertiajs/react'
import { route } from './lib/route'

export default function Layout({ title, children }) {
  return (
    <main className="shell">
      <header className="topbar">
        <strong>{title}</strong>
        <nav>
          <Link href={route('home')}>Home</Link>
          <Link href={route('users.index')}>Users</Link>
        </nav>
      </header>
      {children}
    </main>
  )
}
