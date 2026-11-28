import { useEffect } from 'react';
import { ChevronLeft, ChevronRight, RotateCcw } from 'lucide-react';
import { usePrototypeStore } from './store';

export interface VariantOption {
  key: string;
  name: string;
}

interface PrototypeSwitcherProps {
  variants: VariantOption[];
  current: string;
  onSelect: (key: string) => void;
}

export function PrototypeSwitcher({ variants, current, onSelect }: PrototypeSwitcherProps) {
  const { resetDemo } = usePrototypeStore();

  useEffect(() => {
    if (import.meta.env.MODE === 'production') return;

    const handleKeyDown = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null;
      if (
        target &&
        (target.tagName === 'INPUT' ||
          target.tagName === 'TEXTAREA' ||
          target.isContentEditable)
      ) {
        return;
      }
      const idx = variants.findIndex((v) => v.key === current);
      if (idx === -1) return;
      if (e.key === 'ArrowLeft') {
        e.preventDefault();
        onSelect(variants[(idx - 1 + variants.length) % variants.length].key);
      } else if (e.key === 'ArrowRight') {
        e.preventDefault();
        onSelect(variants[(idx + 1) % variants.length].key);
      }
    };

    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [variants, current, onSelect]);

  if (import.meta.env.MODE === 'production') return null;

  const idx = variants.findIndex((v) => v.key === current);
  const active = variants[idx] ?? variants[0];
  const prev = () => onSelect(variants[(idx - 1 + variants.length) % variants.length].key);
  const next = () => onSelect(variants[(idx + 1) % variants.length].key);

  return (
    <div
      className="fixed bottom-3 left-1/2 -translate-x-1/2 z-50 flex items-center gap-1 rounded-full bg-stone-950/95 text-white px-2 py-1.5 shadow-2xl ring-1 ring-white/15 backdrop-blur"
      role="region"
      aria-label="Prototype variant switcher"
    >
      <button
        type="button"
        onClick={prev}
        className="p-1.5 rounded-full hover:bg-white/15 transition-colors cursor-pointer"
        title="Previous variant (←)"
      >
        <ChevronLeft className="w-4 h-4" />
      </button>

      <div className="px-2 text-xs font-medium tracking-wide whitespace-nowrap select-none">
        <span className="text-amber-300 font-bold">{active.key}</span>
        <span className="text-stone-300"> ({active.name})</span>
      </div>

      <button
        type="button"
        onClick={next}
        className="p-1.5 rounded-full hover:bg-white/15 transition-colors cursor-pointer"
        title="Next variant (→)"
      >
        <ChevronRight className="w-4 h-4" />
      </button>

      <span className="h-4 w-px bg-white/20 mx-0.5" />

      <button
        type="button"
        onClick={resetDemo}
        className="p-1.5 rounded-full text-stone-400 hover:text-white hover:bg-white/15 transition-colors cursor-pointer"
        title="Reset prototype demo data"
      >
        <RotateCcw className="w-3.5 h-3.5" />
      </button>
    </div>
  );
}
