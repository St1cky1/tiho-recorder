import { Redirect } from 'expo-router';

import { useSession } from '@/auth/session';

// Точка входа: куда вести по состоянию сеанса.
export default function Index() {
  const { state } = useSession();
  if (state.status === 'signedIn') return <Redirect href="/home" />;
  if (state.status === 'signedOut') {
    if (state.registration) return <Redirect href="/waiting" />;
    if (state.onboarded) return <Redirect href="/code" />;
    return <Redirect href="/onboarding" />;
  }
  return null;
}
