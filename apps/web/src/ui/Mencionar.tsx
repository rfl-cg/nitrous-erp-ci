import { useQuery } from "@tanstack/react-query";
import { api } from "../lib/session";
import { ErroOpcoes } from "./ErroCarregar";

// Menção com @ nas anotações (venda, orçamento e conta): o seletor escreve «@Nome» no texto e quem estiver no texto é avisado no sino.
// A API só lista quem consegue abrir o registro. O mesmo motor vale para todas as telas de anotações.

const escapar = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

export function useMencoes(entidade: "pedido" | "lancamento", id: string, ligado: boolean) {
  // erro-silencioso: o <Mencionar> mostra a falha desta consulta (ErroOpcoes)
  const q = useQuery({ queryKey: ["mencionaveis", entidade, id], enabled: ligado, staleTime: 60_000, queryFn: () => api.call(api.client.GET("/anotacoes/mencionaveis", { params: { query: { entidade, id } } })) });
  const pessoas = q.data ?? [];
  // o nome mais longo primeiro: «@Ana Paula» não cita também a «Ana»
  const citados = (texto: string) => {
    let resto = texto;
    return [...pessoas]
      .sort((a, b) => b.nome.length - a.nome.length)
      .filter((p) => {
        const re = new RegExp(`@${escapar(p.nome)}(?![\\p{L}\\p{N}])`, "giu");
        const achou = re.test(resto);
        resto = resto.replace(re, " ");
        return achou;
      });
  };
  return { q, pessoas, citados };
}

export function Mencionar({ m, texto, mudar }: { m: ReturnType<typeof useMencoes>; texto: string; mudar: (t: string) => void }) {
  if (!m.pessoas.length) return <ErroOpcoes q={m.q} oque="as pessoas para mencionar" />;
  const citados = m.citados(texto);
  return (
    <div className="mencionar" style={{ display: "flex", gap: 8, flexWrap: "wrap", alignItems: "center", marginTop: 8 }}>
      <select aria-label="Mencionar alguém" data-testid="mencionar" value="" style={{ maxWidth: "100%", height: 34, padding: "0 8px", border: "1px solid var(--border-strong)", borderRadius: "var(--radius)", background: "var(--surface)", color: "var(--text)", font: "inherit" }} onChange={(e) => e.target.value && mudar(`${texto}${texto && !/\s$/.test(texto) ? " " : ""}@${e.target.value} `)}>
        <option value="">@ Mencionar…</option>
        {m.pessoas.map((p) => (
          <option key={p.id} value={p.nome}>
            {p.nome}
          </option>
        ))}
      </select>
      {citados.length > 0 && (
        <small className="muted" role="status">
          Será avisado: {citados.map((p) => p.nome).join(", ")}
        </small>
      )}
    </div>
  );
}
