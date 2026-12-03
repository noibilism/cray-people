import { SessionsList } from '@/components/auth/SessionsList';
import { ProfileNav } from '@/components/employee/profile/ProfileNav';
import { Card, PageHeader } from '@/components/ui/Card';

export const metadata = { title: 'Active sessions' };

export default function SessionsPage() {
  return (
    <div data-testid="page-profile-sessions" className="space-y-5">
      <PageHeader
        title="My profile"
        description="Devices currently signed in to your account. Sign out any you do not recognise."
      />
      <ProfileNav active="sessions" />
      <Card>
        <SessionsList />
      </Card>
    </div>
  );
}
