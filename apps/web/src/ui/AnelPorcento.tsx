/**
 * Anel com a porcentagem no centro (Curva ABC, Fluxo de caixa e Lançamentos).
 * O desenho (raio 15, traço e texto) é este para os três; a cor e o tamanho vêm do CSS
 * da tela, pela `className` (`rel-anel`, `ring`, `ring verde`...). `pct` fora de 0–100 é limitado.
 */
export function AnelPorcento({ pct, className, testid }: { pct: number; className: string; testid?: string }) {
  const r = 15;
  const c = 2 * Math.PI * r;
  const v = Math.max(0, Math.min(100, pct));
  return (
    <svg className={className} viewBox="0 0 38 38" aria-hidden="true" data-testid={testid}>
      <circle className="bg" cx="19" cy="19" r={r} />
      <circle className="fg" cx="19" cy="19" r={r} strokeDasharray={`${(c * v) / 100} ${c}`} />
      <text x="19" y="22" textAnchor="middle">
        {Math.round(v)}%
      </text>
    </svg>
  );
}
