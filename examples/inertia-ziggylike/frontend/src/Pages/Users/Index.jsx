import { Link } from '@inertiajs/react'
import Layout from '../../Layout'
import { route } from '../../lib/route'

export default function Index({ users }) {
  return (
    <Layout title="Users">
      <section className="card">
        <div className="row spread">
          <h1>Users</h1>
          <Link className="button" href={route('users.create')}>
            New user
          </Link>
        </div>
        <ul className="user-list">
          {users.map((user) => (
            <li key={user.id}>
              <Link href={route('users.show', { id: user.id })}>{user.name}</Link>
              <span>{user.email}</span>
            </li>
          ))}
        </ul>
      </section>
    </Layout>
  )
}
