import { Link } from '@inertiajs/react'
import Layout from '../../Layout'
import { route } from '../../lib/route'

export default function Show({ user }) {
  return (
    <Layout title={user.name}>
      <section className="card">
        <h1>{user.name}</h1>
        <dl>
          <dt>ID</dt>
          <dd>{user.id}</dd>
          <dt>Email</dt>
          <dd>{user.email}</dd>
        </dl>
        <p>
          <Link href={route('users.index')}>Back to users</Link>
        </p>
      </section>
    </Layout>
  )
}
