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
  // homônimos: o texto «@Nome» não diz qual deles, então todos são avisados (e o seletor mostra quantos são)
  const porNome = new Map<string, typeof pessoas>();
  for (const p of pessoas) {
    const nome = p.nome.toLocaleLowerCase("pt-BR");
    porNome.set(nome, [...(porNome.get(nome) ?? []), p]);
  }
  const nomes = [...porNome.values()];
  // o nome mais longo primeiro: «@Ana Paula» não cita também a «Ana»
  const citados = (texto: string) => {
    let resto = texto;
    return [...nomes]
      .sort((a, b) => b[0].nome.length - a[0].nome.length)
      .filter((grupo) => {
        const re = new RegExp(`@${escapar(grupo[0].nome)}(?![\\p{L}\\p{N}])`, "giu");
        const achou = re.test(resto);
        resto = resto.replace(re, " ");
        return achou;
      })
      .flat();
  };
  return { q, pessoas, nomes, citados };
}

export function Mencionar({ m, texto, mudar }: { m: ReturnType<typeof useMencoes>; texto: string; mudar: (t: string) => void }) {
  if (!m.pessoas.length) return <ErroOpcoes q={m.q} oque="as pessoas para mencionar" />;
  const citados = m.citados(texto);
  const rotulo = (grupo: (typeof m.nomes)[number]) => (grupo.length > 1 ? `${grupo[0].nome} (${grupo.length} pessoas)` : grupo[0].nome);
  return (
    <div className="mencionar" style={{ display: "flex", gap: 8, flexWrap: "wrap", alignItems: "center", marginTop: 8 }}>
      <select aria-label="Mencionar alguém" data-testid="mencionar" value="" style={{ maxWidth: "100%" }} onChange={(e) => e.target.value && mudar(`${texto}${texto && !/\s$/.test(texto) ? " " : ""}@${e.target.value} `)}>
        <option value="">@ Mencionar…</option>
        {m.nomes.map((grupo) => (
          <option key={grupo[0].id} value={grupo[0].nome}>
            {rotulo(grupo)}
          </option>
        ))}
      </select>
      {citados.length > 0 && (
        <small className="muted" role="status">
          Serão notificados: {m.nomes.filter((g) => citados.includes(g[0])).map(rotulo).join(", ")}
        </small>
      )}
    </div>
  );
}
