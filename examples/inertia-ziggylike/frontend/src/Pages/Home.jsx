import { Link } from '@inertiajs/react'
import Layout from '../Layout'
import { route } from '../lib/route'

export default function Home({ userCount }) {
  return (
    <Layout title="inertia-ziggylike">
      <section className="card">
        <h1>Inertia v3 + React + ziggylike routes</h1>
        <p>
          This link is generated client-side with <code>route('users.index')</code>:
        </p>
        <p>
          <Link className="button" href={route('users.index')}>
            Open {userCount} users
          </Link>
        </p>
        <p className="muted">
          The route table was declared in Go, interpreted by minigo, and embedded as JSON in this page.
        </p>
      </section>
    </Layout>
  )
}
