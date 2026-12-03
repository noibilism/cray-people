import { ChangePasswordForm } from '@/components/auth/PasswordForms';
import { MfaPanel } from '@/components/employee/profile/MfaPanel';
import { ProfileNav } from '@/components/employee/profile/ProfileNav';
import { PageHeader, Panel } from '@/components/ui/Card';

export const metadata = { title: 'Security' };

export default function SecurityPage() {
  return (
    <div data-testid="page-profile-security" className="space-y-5">
      <PageHeader title="My profile" description="Keep your account secure." />
      <ProfileNav active="security" />
      <div className="grid items-start gap-5 lg:grid-cols-2">
        <Panel title="Change password" description="You will be signed out on your other devices.">
          <ChangePasswordForm />
        </Panel>
        <MfaPanel />
      </div>
    </div>
  );
}
