import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import {
  Avatar,
  Breadcrumb,
  Button,
  ButtonLink,
  Card,
  Checkbox,
  Chip,
  CommandPalette,
  CommandPaletteTrigger,
  DataTable,
  DeltaPill,
  Drawer,
  EmptyState,
  ErrorState,
  Field,
  FilterBar,
  FilterChip,
  Icon,
  Input,
  Kpi,
  KpiGrid,
  LoadMore,
  Modal,
  PageHeader,
  Pagination,
  Panel,
  Person,
  Progress,
  SearchInput,
  Select,
  Skeleton,
  SkeletonRows,
  Stepper,
  Stub,
  Switch,
  Tabs,
  Textarea,
  ToastProvider,
  filterCommands,
  useToast,
} from './index';
import { colorFor } from './Avatar';
import { useDebounced } from './FilterBar';

const push = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ push }), usePathname: () => '/' }));

describe('Button', () => {
  it('renders variants, handles clicks and loading', async () => {
    const onClick = vi.fn();
    const { rerender } = render(<Button onClick={onClick}>Save</Button>);
    await userEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(onClick).toHaveBeenCalledOnce();
    rerender(
      <Button loading variant="outline" size="sm" onClick={onClick}>
        Save
      </Button>,
    );
    const b = screen.getByRole('button', { name: 'Save' });
    expect(b).toBeDisabled();
    expect(b).toHaveAttribute('aria-busy', 'true');
  });
  it('defaults to type=button and supports icons', () => {
    render(<Button icon="plus">Add</Button>);
    expect(screen.getByRole('button', { name: 'Add' })).toHaveAttribute('type', 'button');
  });
  it('ButtonLink renders internal and external anchors', () => {
    render(
      <>
        <ButtonLink href="/people">Internal</ButtonLink>
        <ButtonLink href="https://example.com" variant="ghost" icon="external">
          External
        </ButtonLink>
      </>,
    );
    expect(screen.getByRole('link', { name: 'Internal' })).toHaveAttribute('href', '/people');
    expect(screen.getByRole('link', { name: 'External' })).toHaveAttribute('href', 'https://example.com');
  });
});

describe('display primitives', () => {
  it('Chip shows a dot except for solid kinds', () => {
    const { container, rerender } = render(<Chip kind="good">Paid</Chip>);
    expect(container.querySelectorAll('span span')).toHaveLength(1);
    rerender(<Chip kind="navy">Solid</Chip>);
    expect(container.querySelectorAll('span span')).toHaveLength(0);
  });
  it('DeltaPill is accessible and respects invert', () => {
    const { rerender } = render(<DeltaPill value={4} />);
    expect(screen.getByText(/Up/)).toBeInTheDocument();
    rerender(<DeltaPill value={-2.5} invert />);
    expect(screen.getByText(/Down/)).toBeInTheDocument();
    rerender(<DeltaPill value={0} />);
    expect(screen.getByText(/No change/)).toBeInTheDocument();
  });
  it('Avatar shows initials with a stable colour, or an image', () => {
    const { container } = render(<Avatar name="Amina Okafor" />);
    expect(container).toHaveTextContent('AO');
    expect(colorFor('x')).toBe(colorFor('x'));
    render(<Avatar name="Img" src="https://img.test/a.png" size={32} />);
  });
  it('Person, Card, Panel, PageHeader, Icon', () => {
    render(
      <>
        <Person name="Kwame Mensah" sub="Engineering" />
        <Card>Body</Card>
        <Panel title="Panel title" description="desc" actions={<button>Act</button>}>
          Inner
        </Panel>
        <PageHeader title="Page" description="About" actions={<button>Go</button>} />
        <Icon name="home" label="Home icon" />
      </>,
    );
    expect(screen.getByText('Engineering')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Panel title' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { level: 1, name: 'Page' })).toBeInTheDocument();
    expect(screen.getByRole('img', { name: 'Home icon' })).toBeInTheDocument();
  });
  it('Progress exposes aria values and clamps', () => {
    const { rerender } = render(<Progress label="Done" value={30} />);
    expect(screen.getByRole('progressbar', { name: 'Done' })).toHaveAttribute('aria-valuenow', '30');
    rerender(<Progress label="Done" value={500} max={100} />);
    expect(screen.getByRole('progressbar').firstElementChild).toHaveStyle({ width: '100%' });
    rerender(<Progress label="Done" value={5} max={0} />);
    expect(screen.getByRole('progressbar').firstElementChild).toHaveStyle({ width: '0%' });
  });
  it('Stepper marks the current step for assistive tech', () => {
    render(<Stepper steps={['One', 'Two', 'Three']} current={1} />);
    expect(screen.getByText(/Two/).closest('li')).toHaveAttribute('aria-current', 'step');
    expect(screen.getByText(/One/)).toHaveTextContent('(completed)');
  });
  it('Breadcrumb links all but the last item', () => {
    render(<Breadcrumb items={[{ label: 'Tenants', href: '/platform/tenants' }, { label: 'Acme' }]} />);
    expect(screen.getByRole('link', { name: 'Tenants' })).toHaveAttribute('href', '/platform/tenants');
    expect(screen.getByText('Acme').closest('li')).toHaveAttribute('aria-current', 'page');
  });
  it('Tabs mark the active link', () => {
    render(
      <Tabs
        items={[
          { label: 'A', href: '/a' },
          { label: 'B', href: '/b', count: 3 },
        ]}
        active="/b"
      />,
    );
    expect(screen.getByRole('link', { name: /B/ })).toHaveAttribute('aria-current', 'page');
    expect(screen.getByRole('link', { name: 'A' })).not.toHaveAttribute('aria-current');
  });
  it('Kpi renders value, delta and sparkline', () => {
    render(
      <KpiGrid>
        <Kpi label="Headcount" value="268" delta={3} sub="vs last month" spark={[1, 3, 2, 5]} />
      </KpiGrid>,
    );
    expect(screen.getByText('268')).toBeInTheDocument();
    expect(screen.getByRole('img', { name: 'Headcount trend' })).toBeInTheDocument();
  });
  it('Skeleton, EmptyState, ErrorState, Stub', async () => {
    const retry = vi.fn();
    render(
      <>
        <Skeleton />
        <SkeletonRows rows={2} />
        <EmptyState title="Nothing here" description="Add one" action={<button>Add</button>} />
        <ErrorState message="Boom" requestId="req_9" onRetry={retry} />
        <Stub title="Soon" board="X.dc.html" />
      </>,
    );
    expect(screen.getByText('Reference req_9')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(retry).toHaveBeenCalled();
    expect(screen.getByText(/X\.dc\.html/)).toBeInTheDocument();
  });
});

describe('forms', () => {
  it('Field wires label, hint and error to the control', () => {
    render(
      <Field label="Email" hint="Work address" error="Required" required>
        <Input />
      </Field>,
    );
    const input = screen.getByLabelText(/Email/);
    expect(input).toHaveAttribute('aria-invalid', 'true');
    const describedBy = input.getAttribute('aria-describedby') ?? '';
    expect(describedBy.split(' ')).toHaveLength(2);
    expect(screen.getByRole('alert')).toHaveTextContent('Required');
    expect(screen.getByText('Work address')).toBeInTheDocument();
  });
  it('Select, Textarea and Checkbox work', async () => {
    const onChange = vi.fn();
    render(
      <>
        <Field label="Plan">
          <Select defaultValue="a" onChange={onChange}>
            <option value="a">A</option>
            <option value="b">B</option>
          </Select>
        </Field>
        <Field label="Notes">
          <Textarea />
        </Field>
        <Checkbox label="Agree" description="Terms" />
      </>,
    );
    await userEvent.selectOptions(screen.getByLabelText('Plan'), 'b');
    expect(onChange).toHaveBeenCalled();
    await userEvent.type(screen.getByLabelText('Notes'), 'hi');
    expect(screen.getByLabelText('Notes')).toHaveValue('hi');
    await userEvent.click(screen.getByLabelText(/Agree/));
    expect(screen.getByLabelText(/Agree/)).toBeChecked();
  });
  it('Switch toggles with aria-checked', async () => {
    function Host() {
      const [on, setOn] = useState(false);
      return <Switch checked={on} onChange={setOn} label="Enable" />;
    }
    render(<Host />);
    const sw = screen.getByRole('switch', { name: 'Enable' });
    expect(sw).toHaveAttribute('aria-checked', 'false');
    await userEvent.click(sw);
    expect(sw).toHaveAttribute('aria-checked', 'true');
  });
});

describe('table', () => {
  type Row = { id: string; name: string };
  const cols = [
    { key: 'n', header: 'Name', cell: (r: Row) => r.name },
    { key: 'i', header: 'Id', cell: (r: Row) => r.id, align: 'right' as const },
  ];
  it('renders headers with scope, rows and click handling', async () => {
    const onRowClick = vi.fn();
    render(
      <DataTable
        caption="People"
        columns={cols}
        rows={[{ id: '1', name: 'Ada' }]}
        rowKey={(r) => r.id}
        onRowClick={onRowClick}
      />,
    );
    expect(screen.getByRole('columnheader', { name: 'Name' })).toHaveAttribute('scope', 'col');
    await userEvent.click(screen.getByText('Ada'));
    expect(onRowClick).toHaveBeenCalledWith({ id: '1', name: 'Ada' });
    expect(screen.getByRole('region', { name: 'People' })).toHaveAttribute('tabindex', '0');
  });
  it('shows the empty message', () => {
    render(<DataTable columns={cols} rows={[]} rowKey={(r) => r.id} empty="No people" />);
    expect(screen.getByText('No people')).toBeInTheDocument();
  });
});

describe('Pagination', () => {
  it('summarises and navigates', async () => {
    const onChange = vi.fn();
    render(<Pagination page={2} pageSize={10} total={95} onChange={onChange} />);
    expect(screen.getByText('Showing 11-20 of 95')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Next page' }));
    expect(onChange).toHaveBeenCalledWith(3);
    await userEvent.click(screen.getByRole('button', { name: 'Previous page' }));
    expect(onChange).toHaveBeenCalledWith(1);
    expect(screen.getByRole('button', { name: 'Page 2' })).toHaveAttribute('aria-current', 'page');
    expect(screen.getAllByText('…').length).toBeGreaterThan(0);
  });
  it('disables edges and handles no rows', () => {
    render(<Pagination page={1} pageSize={10} total={0} onChange={() => undefined} />);
    expect(screen.getByText('Showing 0-0 of 0')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Previous page' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Next page' })).toBeDisabled();
  });
  it('LoadMore only shows when there is more', async () => {
    const onLoad = vi.fn();
    const { rerender } = render(<LoadMore hasMore={false} onLoad={onLoad} />);
    expect(screen.queryByRole('button')).toBeNull();
    rerender(<LoadMore hasMore onLoad={onLoad} />);
    await userEvent.click(screen.getByRole('button', { name: 'Load more' }));
    expect(onLoad).toHaveBeenCalled();
  });
});

describe('filters', () => {
  it('SearchInput and FilterChip', async () => {
    const onChange = vi.fn();
    const onClick = vi.fn();
    render(
      <FilterBar actions={<button>Export</button>}>
        <SearchInput value="" onChange={onChange} placeholder="Search people" />
        <FilterChip active onClick={onClick}>
          Active
        </FilterChip>
      </FilterBar>,
    );
    await userEvent.type(screen.getByRole('searchbox', { name: 'Search people' }), 'a');
    expect(onChange).toHaveBeenCalledWith('a');
    expect(screen.getByRole('button', { name: 'Active' })).toHaveAttribute('aria-pressed', 'true');
    await userEvent.click(screen.getByRole('button', { name: 'Active' }));
    expect(onClick).toHaveBeenCalled();
  });
  it('useDebounced delays updates', async () => {
    vi.useFakeTimers();
    function Host({ v }: { v: string }) {
      return <p>{useDebounced(v, 200)}</p>;
    }
    const { rerender } = render(<Host v="a" />);
    rerender(<Host v="b" />);
    expect(screen.getByText('a')).toBeInTheDocument();
    act(() => {
      vi.advanceTimersByTime(250);
    });
    expect(screen.getByText('b')).toBeInTheDocument();
    vi.useRealTimers();
  });
});

describe('overlays', () => {
  it('Modal shows title, closes on button and Esc-like close event', async () => {
    const onClose = vi.fn();
    const { container, rerender } = render(
      <Modal open onClose={onClose} title="Confirm" description="Sure?" footer={<button>OK</button>}>
        Content
      </Modal>,
    );
    const dialog = container.querySelector('dialog') as HTMLDialogElement;
    expect(dialog).toHaveAttribute('open');
    expect(screen.getByText('Content')).toBeInTheDocument();
    expect(dialog).toHaveAttribute('aria-labelledby');
    fireEvent.click(screen.getByLabelText('Close', { selector: 'button' }));
    expect(onClose).toHaveBeenCalled();
    fireEvent.click(dialog); // backdrop click
    expect(onClose).toHaveBeenCalledTimes(2);
    rerender(
      <Modal open={false} onClose={onClose} title="Confirm">
        Content
      </Modal>,
    );
    expect(dialog).not.toHaveAttribute('open');
  });
  it('non-dismissible Modal ignores backdrop clicks', () => {
    const onClose = vi.fn();
    const { container } = render(
      <Modal open onClose={onClose} title="Locked" dismissible={false}>
        x
      </Modal>,
    );
    fireEvent.click(container.querySelector('dialog') as HTMLDialogElement);
    expect(onClose).not.toHaveBeenCalled();
  });
  it('Drawer renders', () => {
    const { container } = render(
      <Drawer open onClose={() => undefined} title="Drawer">
        Side
      </Drawer>,
    );
    expect(container.querySelector('dialog')).toHaveAttribute('open');
    expect(screen.getByText('Side')).toBeInTheDocument();
  });
});

describe('Toast', () => {
  it('shows, announces and dismisses toasts', async () => {
    function Host() {
      const t = useToast();
      return (
        <>
          <button onClick={() => t.success('Saved', 'All good')}>ok</button>
          <button onClick={() => t.error('Failed')}>bad</button>
          <button onClick={() => t.info('FYI')}>info</button>
        </>
      );
    }
    render(
      <ToastProvider>
        <Host />
      </ToastProvider>,
    );
    await userEvent.click(screen.getByText('ok'));
    await userEvent.click(screen.getByText('bad'));
    await userEvent.click(screen.getByText('info'));
    expect(screen.getAllByRole('status')).toHaveLength(2);
    expect(screen.getByRole('alert')).toHaveTextContent('Failed');
    await userEvent.click(within(screen.getByRole('alert')).getByLabelText('Dismiss'));
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
  });
  it('throws outside a provider', () => {
    function Bad() {
      useToast();
      return null;
    }
    const spy = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    expect(() => render(<Bad />)).toThrow(/ToastProvider/);
    spy.mockRestore();
  });
});

describe('CommandPalette', () => {
  const items = [
    { id: 'p', label: 'People', group: 'Go to', href: '/admin/people' },
    { id: 'r', label: 'Reports', group: 'Go to', href: '/admin/reports', keywords: 'analytics' },
    { id: 'a', label: 'Custom action', group: 'Actions', onSelect: vi.fn() },
  ];
  it('filters by label, group and keywords', () => {
    expect(filterCommands(items, '')).toHaveLength(3);
    expect(filterCommands(items, 'peop')).toHaveLength(1);
    expect(filterCommands(items, 'analytics')[0]?.id).toBe('r');
    expect(filterCommands(items, 'actions')[0]?.id).toBe('a');
  });
  it('navigates with the keyboard and routes on Enter', async () => {
    const onOpenChange = vi.fn();
    render(<CommandPalette items={items} open onOpenChange={onOpenChange} />);
    const input = screen.getByRole('combobox', { name: 'Search commands', hidden: true });
    expect(screen.getAllByRole('option', { hidden: true })).toHaveLength(3);
    fireEvent.keyDown(input, { key: 'ArrowDown' });
    expect(screen.getAllByRole('option', { hidden: true })[1]).toHaveAttribute('aria-selected', 'true');
    fireEvent.keyDown(input, { key: 'Enter' });
    expect(push).toHaveBeenCalledWith('/admin/reports');
    expect(onOpenChange).toHaveBeenCalledWith(false);
    fireEvent.change(input, { target: { value: 'zzz' } });
    expect(screen.getByText(/No results/)).toBeInTheDocument();
  });
  it('runs onSelect actions and opens with Ctrl+K', () => {
    const onOpenChange = vi.fn();
    render(<CommandPalette items={items} open onOpenChange={onOpenChange} />);
    fireEvent.click(screen.getByText('Custom action'));
    expect(items[2]?.onSelect).toHaveBeenCalled();
    fireEvent.keyDown(window, { key: 'k', ctrlKey: true });
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });
  it('trigger button announces the shortcut', async () => {
    const onClick = vi.fn();
    render(<CommandPaletteTrigger onClick={onClick} placeholder="Search" />);
    await userEvent.click(screen.getByRole('button', { name: 'Search (Command K)' }));
    expect(onClick).toHaveBeenCalled();
  });
});
