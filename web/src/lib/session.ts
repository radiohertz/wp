import { api } from './api';
import { call } from './call.svelte';
import { room } from './room.svelte';

export async function signOut() {
  const wasAdmin = room.isAdmin;
  await call.leave();
  room.disconnect();
  await api.post('/api/logout').catch(() => {});
  location.href = wasAdmin ? '/login' : '/';
}
