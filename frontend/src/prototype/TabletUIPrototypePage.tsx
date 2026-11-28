// Three structurally different tablet-first Recipe Lab UI variants, switchable via ?variant=A|B|C, on /prototype/tablet-ui.
import { useSearchParams } from 'react-router-dom';
import { PrototypeSwitcher, type VariantOption } from './PrototypeSwitcher';
import { PrototypeStoreProvider } from './store';
import { VariantA } from './VariantA';
import { VariantB } from './VariantB';
import { VariantC } from './VariantC';

const VARIANTS: VariantOption[] = [
  { key: 'A', name: 'Kitchen Split' },
  { key: 'B', name: 'Countertop Dock' },
  { key: 'C', name: 'Workbench Table' },
];

function TabletUIPrototypeInner() {
  const [searchParams, setSearchParams] = useSearchParams();
  const raw = (searchParams.get('variant') ?? 'A').toUpperCase();
  const current = VARIANTS.some((v) => v.key === raw) ? raw : 'A';

  const handleSelect = (key: string) => {
    setSearchParams({ variant: key }, { replace: true });
  };

  return (
    <>
      {current === 'A' && <VariantA />}
      {current === 'B' && <VariantB />}
      {current === 'C' && <VariantC />}
      <PrototypeSwitcher variants={VARIANTS} current={current} onSelect={handleSelect} />
    </>
  );
}

export default function TabletUIPrototypePage() {
  return (
    <PrototypeStoreProvider>
      <TabletUIPrototypeInner />
    </PrototypeStoreProvider>
  );
}
