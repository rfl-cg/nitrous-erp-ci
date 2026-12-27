import { brl } from "../../lib/format";
import { Field, Select } from "../../ui/ui";
import { ErroApoio } from "../../ui/ErroCarregar";
import { OQUE, useFinPlano, type Tipo } from "./comum";
import { useCentros } from "../../lib/listas-apoio";
import { parseNum } from "../../lib/numeros";
import { SelectBusca } from "../../ui/SelectBusca";

/** YT-02: conta do plano de contas e centro de custo de cada linha da baixa (juros e multa, desconto, tarifa). Vazio = categoria padrão da DRE. */
export type Classificacao = { juros_plano: string; juros_centro: string; desconto_plano: string; desconto_centro: string; tarifa_plano: string; tarifa_centro: string };
export const classificacaoVazia: Classificacao = { juros_plano: "", juros_centro: "", desconto_plano: "", desconto_centro: "", tarifa_plano: "", tarifa_centro: "" };

type Linha = "juros" | "desconto" | "tarifa";
export type ValoresLinhas = Record<Linha, number>;

/** Campos do corpo da API para as linhas que têm valor (o que não tem valor não leva conta, senão a API recusa). */
export function classificacaoParaApi(c: Classificacao, v: ValoresLinhas) {
  const um = (l: Linha) => (v[l] > 0 && c[`${l}_plano`] ? { plano: c[`${l}_plano`], centro: c[`${l}_centro`] || undefined } : { plano: undefined, centro: undefined });
  const j = um("juros"), d = um("desconto"), t = um("tarifa");
  return {
    juros_plano_conta_id: j.plano,
    juros_centro_custo_id: j.centro,
    desconto_plano_conta_id: d.plano,
    desconto_centro_custo_id: d.centro,
    tarifa_plano_conta_id: t.plano,
    tarifa_centro_custo_id: t.centro,
  };
}

const ROTULO: Record<Linha, string> = { juros: "Juros e multa", desconto: "Desconto", tarifa: "Tarifa bancária" };
const PADRAO: Record<Linha, (t: Tipo) => string> = {
  juros: (t) => (t === "pagar" ? "Juros/multas pagos" : "Juros/multas recebidos"),
  desconto: (t) => (t === "pagar" ? "Descontos recebidos" : "Descontos concedidos"),
  tarifa: () => "Taxas/tarifas bancárias",
};

export function ClassificacaoLinhas({ tipo, valores, valor, onChange, erros, mostrar }: { tipo: Tipo; valores: ValoresLinhas; valor: Classificacao; onChange: (c: Classificacao) => void; erros: Record<string, string>; mostrar?: Linha[] }) {
  const plano = useFinPlano();
  const centros = useCentros();
  const linhas = (["juros", "desconto", "tarifa"] as Linha[]).filter((l) => (mostrar ?? ["juros", "desconto", "tarifa"]).includes(l) && valores[l] > 0);
  if (linhas.length === 0) return null;
  // o sentido da conta segue o da linha: juros a pagar e tarifa são despesa; desconto obtido é receita (e o inverso no a receber)
  const mov = (l: Linha) => (l === "tarifa" ? "pagamento" : (l === "juros") === (tipo === "pagar") ? "pagamento" : "recebimento");
  const opcoes = (l: Linha) => (plano.data ?? []).filter((p) => p.nivel === 3 && p.ativo && p.movimentacao === mov(l)).map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }));
  const set = (k: keyof Classificacao, v: string) => onChange({ ...valor, [k]: v, ...(k.endsWith("_plano") && !v ? { [k.replace("_plano", "_centro")]: "" } : {}) });
  return (
    <div className="baixa-classif" data-testid="baixa-classificacao" style={{ marginTop: 14 }}>
      <p style={{ margin: "0 0 8px", color: "var(--text-2)" }}>
        <b>Em que conta cai cada linha?</b> Opcional: sem escolher, vai para a categoria padrão da DRE.
      </p>
      <ErroApoio consultas={[[plano, OQUE.plano], [centros, OQUE.centros]]} />
      {linhas.map((l) => (
        <div key={l} className="fgrid g2" style={{ marginBottom: 8 }}>
          <Field label={`${ROTULO[l]} · ${brl(valores[l])}: conta do plano`} error={erros[`${l}_plano_conta_id`]}>
            <SelectBusca value={valor[`${l}_plano`]} onChange={(e) => set(`${l}_plano`, e.target.value)} placeholder={`Padrão (${PADRAO[l](tipo)})`} options={opcoes(l)} data-testid={`classif-${l}-plano`} />
          </Field>
          <Field label="Centro de custo" error={erros[`${l}_centro_custo_id`]}>
            <Select value={valor[`${l}_centro`]} onChange={(e) => set(`${l}_centro`, e.target.value)} disabled={!valor[`${l}_plano`]} placeholder="Nenhum" options={(centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} data-testid={`classif-${l}-centro`} />
          </Field>
        </div>
      ))}
    </div>
  );
}

export const somaJuros = (juros: string, multa: string) => parseNum(juros) + parseNum(multa);
