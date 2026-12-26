// IA-V2-06: chips com os registros que a resposta do Assistente cita. O servidor já conferiu cada um na empresa; aqui só se escolhe a tela.
import { ArrowUpRight } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import type { Schemas } from "@nitrous/api-client";

type Fonte = Schemas["IAFonte"];

/** Rota da tela de cada tipo de registro. */
export function rotaDaFonte(f: Pick<Fonte, "tipo" | "id">): string {
  switch (f.tipo) {
    case "cliente": return `/cadastros/clientes/${f.id}`;
    case "produto": return `/itens/produtos/${f.id}`;
    case "venda": return `/vendas/${f.id}`;
    case "orcamento": return `/orcamentos/${f.id}`;
    case "conta_receber": return `/financeiro/contas-a-receber/${f.id}`;
    default: return `/financeiro/contas-a-pagar/${f.id}`;
  }
}

export default function Fontes({ fontes, aoAbrir }: { fontes: Fonte[]; aoAbrir?: () => void }) {
  const nav = useNavigate();
  if (fontes.length === 0) return null;
  return (
    <div className="cv-fontes" role="group" aria-label="Fontes da resposta" data-testid="ia-fontes">
      {fontes.map((f) => (
        <button key={f.id} type="button" className="cv-fonte" data-testid="ia-fonte" onClick={() => { void nav({ to: rotaDaFonte(f) } as never); aoAbrir?.(); }}>
          <span>{f.rotulo}</span><ArrowUpRight className="ic sm" />
        </button>
      ))}
    </div>
  );
}
