import { numeroCasas } from "../../lib/numeros";
export const nota1 = (v?: number | null) => (v === undefined || v === null ? "—" : numeroCasas(v, 1));

/** Faixa da nota do fornecedor (0 a 10, FOR-02): bom, atenção e ruim. Sem nota, «Sem dados» (nunca zero). */
export const AVISO_VISAO_PARCIAL = "Visão parcial: só as lojas que você acessa.";

export function NotaFornecedor({ nota, parcial }: { nota?: number | null; parcial?: boolean }) {
  const dica = parcial ? AVISO_VISAO_PARCIAL : undefined;
  if (nota === undefined || nota === null) return <span className="status s-draft" title={dica}>Sem dados</span>;
  return (
    <span className={`status ${nota >= 8 ? "s-ok" : nota >= 6 ? "s-wait" : "s-cancel"}`} title={dica}>
      {nota1(nota)}
      {parcial && <span aria-label="visão parcial"> *</span>}
    </span>
  );
}
