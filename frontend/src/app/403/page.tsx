import { Forbidden } from '@/components/auth/Forbidden';

export const metadata = { title: 'No access' };
export default function Page() {
  return <Forbidden />;
}
