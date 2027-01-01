// OE-07: de/para dos campos sensíveis que a auditoria guarda em `dados.mudancas` (lista declarada no servidor).
const ROTULOS: Record<string, string> = {
  valor_venda: "Preço de venda",
  custo: "Custo",
  despesas_acessorias: "Despesas acessórias",
  outras_despesas: "Outras despesas",
  comissao_pct: "Comissão (%)",
  comissao_liberacao: "Liberação da comissão",
  desconto_max_pct: "Desconto máximo (%)",
  ativo: "Ativo",
  valor: "Valor",
  desconto: "Desconto",
  juros: "Juros",
  vencimento: "Vencimento",
  situacao: "Situação",
};

const mostra = (v: unknown) => (v === null || v === undefined || v === "" ? "—" : v === true ? "sim" : v === false ? "não" : String(v));

export function mudancasTexto(dados: unknown): string[] {
  const m = (dados as { mudancas?: Record<string, { de?: unknown; para?: unknown; rotulo?: string }> } | null)?.mudancas;
  if (!m) return [];
  return Object.entries(m).map(([k, v]) => `${k.startsWith("preco:") ? `Preço (${v.rotulo ?? k.slice(6)})` : (ROTULOS[k] ?? k)}: ${mostra(v.de)} → ${mostra(v.para)}`);
}

export function Mudancas({ dados }: { dados: unknown }) {
  const linhas = mudancasTexto(dados);
  return (
    <>
      {linhas.map((l) => (
        <small className="mudancas" key={l}>
          {l}
        </small>
      ))}
    </>
  );
}
