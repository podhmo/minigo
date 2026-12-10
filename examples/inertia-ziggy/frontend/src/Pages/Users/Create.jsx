import { useForm } from '@inertiajs/react'
import Layout from '../../Layout'
import { route } from '../../lib/route'

export default function Create() {
  const { data, setData, post, processing, errors } = useForm({ name: '' })

  function submit(event) {
    event.preventDefault()
    post(route('users.store'))
  }

  return (
    <Layout title="New user">
      <section className="card">
        <h1>New user</h1>
        <form onSubmit={submit}>
          <label htmlFor="name">Name</label>
          <input
            id="name"
            name="name"
            value={data.name}
            onChange={(event) => setData('name', event.target.value)}
            autoFocus
          />
          {errors.name && <p className="error">{errors.name}</p>}
          <button className="button" type="submit" disabled={processing}>
            Create
          </button>
        </form>
      </section>
    </Layout>
  )
}
