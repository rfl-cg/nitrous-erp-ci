import type { Schemas } from "@nitrous/api-client";
import { CopySimple, Sparkle } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { brl } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Button, Empty, Field, Input, useToast } from "../../ui/ui";
import { useFuncionariosOpcoes } from "../../lib/listas-apoio";
import { ErroApoio } from "../../ui/ErroCarregar";
import { LinhaDoRanking, useMetasRanking } from "../campo/MetasCampo";
import { msgErroSimples } from "../../lib/erro";
import { capitalizar, fmtMesAno, mesAnterior, mesISO } from "../../lib/datas";
import { useModoUI } from "../../shell/modo-ui";
import { digits } from "../../lib/format";
import { numeroPlano } from "../../lib/numeros";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import "../campo/crm-campo.css";
import "../campo/crm-campo-f2.css";
import "./crm-campo-gestor.css";
import { SelectBusca } from "../../ui/SelectBusca";

type Linha = Schemas["LinhaRanking"];
const somaMes = (m: string, n: number) => mesAnterior(m, -n);
const rotuloMes = (m: string) => fmtMesAno(`${m}-15T12:00:00`);
const virgula = (v: string | null | undefined) => (v ? numeroPlano(Number(v), 2) : "");
const ehNovosMeta = (l: Linha, tipo: string) => l.detalhe?.metas.find((m) => m.tipo === tipo);
const cota = (l: Linha, tipo: string) => { const m = ehNovosMeta(l, tipo); return m && m.meta ? `${m.realizado}/${m.meta}` : m ? m.realizado : "—"; };

/** Formulário das metas de um vendedor no mês: valor (a mesma meta de Vendas › Metas), positivação, mix, clientes novos e bônus. */
function FormMetas({ vendedor, mes, podeEditar, onSalvo }: { vendedor: { id: string; nome: string }; mes: string; podeEditar: boolean; onSalvo: () => void }) {
  const toast = useToast();
  const q = useQuery({ queryKey: ["crm", "metas-vendedor", vendedor.id, mes], queryFn: () => api.call(api.client.GET("/crm-campo/metas/{vendedor_id}", { params: { path: { vendedor_id: vendedor.id }, query: { mes } } })) });
  const [f, setF] = useState({ valor: "", pos: "", mix: "", novos: "", bonusMix: "", bonusMeta: "" });
  const d = q.data;
  useEffect(() => {
    if (!d) return;
    setF({ valor: virgula(d.valor), pos: d.positivacao_pct?.toString() ?? "", mix: d.mix_linhas?.toString() ?? "", novos: d.clientes_novos?.toString() ?? "", bonusMix: Number(d.bonus_mix) > 0 ? virgula(d.bonus_mix) : "", bonusMeta: Number(d.bonus_meta) > 0 ? virgula(d.bonus_meta) : "" });
  }, [d]);
  const salvar = useMutation({
    mutationFn: () => api.call(api.client.PUT("/crm-campo/metas/{vendedor_id}", { params: { path: { vendedor_id: vendedor.id } }, body: {
      mes, valor: f.valor || undefined, limpar_valor: !f.valor && !!d?.valor ? true : undefined, positivacao_pct: f.pos ? Number(f.pos) : undefined, mix_linhas: f.mix ? Number(f.mix) : undefined,
      clientes_novos: f.novos !== "" ? Number(f.novos) : undefined, bonus_mix: f.bonusMix || undefined, bonus_meta: f.bonusMeta || undefined } })),
    onSuccess: () => { toast("Metas salvas"); onSalvo(); },
    onError: (e) => toast(msgErroSimples(e), "erro"),
  });
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF((x) => ({ ...x, [k]: e.target.value }));
  const so = (k: keyof typeof f) => (e: { target: { value: string } }) => setF((x) => ({ ...x, [k]: digits(e.target.value) }));
  const ocultos = !!d && d.bonus_mix === ""; // vazio = a API escondeu os valores (meta de valor, bônus e sugestão) de outro vendedor
  const sg = ocultos ? undefined : d?.sugestao;
  const usarSugestao = () => sg && setF((x) => ({ ...x, valor: virgula(sg.valor) || x.valor, pos: sg.positivacao_pct?.toString() ?? x.pos, mix: sg.mix_linhas?.toString() ?? x.mix, novos: sg.clientes_novos?.toString() ?? x.novos }));
  return (
    <div className="card pn-card" data-testid="metas-form">
      <h3>Metas de {vendedor.nome}<small>{rotuloMes(mes)}</small></h3>
      <CorpoDaLista q={q} oque="as metas do vendedor">{() => (
        <div className="mt-form" style={{ padding: 0 }}>
          {sg && sg.meses_base > 0 && (
            <p className="mt-sug" data-testid="metas-sugestao">Sugerido pelas vendas dos últimos {sg.meses_base} {sg.meses_base === 1 ? "mês" : "meses"}: {sg.valor ? brl(sg.valor) : "—"}{sg.positivacao_pct ? `, positivação ${sg.positivacao_pct}%` : ""}{sg.mix_linhas ? `, mix ${sg.mix_linhas}` : ""}{sg.clientes_novos != null ? `, ${sg.clientes_novos} novos` : ""}. {podeEditar && <button type="button" onClick={usarSugestao} data-testid="metas-usar-sugestao">Usar a sugestão</button>}</p>
          )}
          {ocultos && <p className="crm-dica" data-testid="metas-ocultas">Os valores de outro vendedor (meta de vendas, bônus e sugestão) são exibidos apenas com as permissões de editar metas de venda ou ver comissões de todos.</p>}
          {!ocultos && <Field label="Vendas (R$)"><Input kind="moeda" value={f.valor} onChange={set("valor")} disabled={!podeEditar} placeholder="0,00" aria-label="Meta de vendas" data-testid="metas-valor" /></Field>}
          <Field label="Positivação (% da carteira)"><Input kind="inteiro" value={f.pos} onChange={so("pos")} disabled={!podeEditar} aria-label="Meta de positivação" data-testid="metas-pos" /></Field>
          <Field label="Mix (linhas de produto)" hint="Grupos de produtos diferentes vendidos no mês."><Input kind="inteiro" value={f.mix} onChange={so("mix")} disabled={!podeEditar} aria-label="Meta de mix" data-testid="metas-mix" /></Field>
          <Field label="Clientes novos"><Input kind="inteiro" value={f.novos} onChange={so("novos")} disabled={!podeEditar} aria-label="Meta de clientes novos" data-testid="metas-novos" /></Field>
          {!ocultos && <Field label="Bônus por atingir o mix (R$)"><Input kind="moeda" value={f.bonusMix} onChange={set("bonusMix")} disabled={!podeEditar} placeholder="0,00" aria-label="Bônus do mix" /></Field>}
          {!ocultos && <Field label="Bônus por atingir valor e positivação (R$)"><Input kind="moeda" value={f.bonusMeta} onChange={set("bonusMeta")} disabled={!podeEditar} placeholder="0,00" aria-label="Bônus da meta" /></Field>}
          {podeEditar ? <Button className="btn primary" carregando={salvar.isPending} onClick={() => salvar.mutate()} data-testid="metas-salvar">Salvar metas</Button> : <p className="crm-dica">Para definir metas é necessária a permissão de editar metas de venda.</p>}
        </div>
      )}</CorpoDaLista>
    </div>
  );
}

/** Vendas › CRM de campo › Metas e ranking: o ranking da equipe com o ritmo esperado e a comissão prevista, e as metas de cada vendedor. */
export function MetasTab() {
  const can = useCan();
  const celular = useModoUI() === "celular";
  const toast = useToast();
  const qc = useQueryClient();
  const [mes, setMes] = useState(mesISO());
  const [sel, setSel] = useState<string>("");
  const q = useMetasRanking(mes);
  const vends = useFuncionariosOpcoes();
  const r = q.data;
  const podeEditar = can("vendas.metas.editar");
  useEffect(() => { if (r && !sel) setSel(r.ranking[0]?.vendedor_id ?? ""); }, [r, sel]);
  const atual = sel ? { vendedor_id: sel, nome: r?.ranking.find((l) => l.vendedor_id === sel)?.nome ?? vends.data?.find((o) => o.value === sel)?.label ?? "" } : undefined;
  const copiar = useMutation({
    mutationFn: () => api.call(api.client.POST("/crm-campo/metas/copiar", { body: { de: somaMes(mes, -1), para: mes } })),
    onSuccess: (x) => { toast(x.copiadas === 0 ? "Nada a copiar: o mês anterior não tem metas novas para este mês" : `Metas copiadas de ${rotuloMes(somaMes(mes, -1))} (${x.copiadas})`); void qc.invalidateQueries({ queryKey: ["crm"] }); },
    onError: (e) => toast(msgErroSimples(e), "erro"),
  });
  const verComissao = !!r?.equipe?.comissao_prevista;
  return (
    <div className="crm-g-corpo" data-testid="crm-metas">
      <div className="toolbar">
        <div className="crm-semana" role="group" aria-label="Mês">
          <button type="button" className="btn" onClick={() => setMes(somaMes(mes, -1))} aria-label="Mês anterior" data-testid="metas-mes-anterior">‹</button>
          <b style={celular ? undefined : { textTransform: "capitalize" }} data-testid="metas-mes">{celular ? capitalizar(rotuloMes(mes)) : rotuloMes(mes)}</b>
          <button type="button" className="btn" onClick={() => setMes(somaMes(mes, 1))} aria-label="Próximo mês" data-testid="metas-mes-proximo">›</button>
        </div>
        {podeEditar && <Field label="Definir metas de"><SelectBusca value={sel} onChange={(e) => setSel(e.target.value)} options={vends.data ?? []} placeholder="Selecione o vendedor" aria-label="Vendedor das metas" data-testid="metas-vendedor" /></Field>}
        {podeEditar && <Button className="btn" carregando={copiar.isPending} onClick={() => copiar.mutate()} data-testid="metas-copiar"><CopySimple className="ic" />Copiar de {rotuloMes(somaMes(mes, -1))}</Button>}
      </div>
      <ErroApoio consultas={[[vends, "os vendedores"]]} />
      <CorpoDaLista q={q} oque="o ranking" vazio={!r ? <Empty title="Metas indisponíveis" text="Não foi possível carregar o ranking agora." /> : null}>{() => r && (
        <div className="pn-duas">
          <div className="card crm-tabela">
            <h3 className="crm-h3">Ranking de vendas <small>dia {r.dias_passados} de {r.dias_mes} · traço preto = ritmo esperado ({r.esperado_pct}%)</small></h3>
            {r.ranking.length === 0 ? <Empty title="Nenhuma meta ou venda neste mês" text={celular ? "Selecione um vendedor em “Definir metas de”." : "Defina as metas dos vendedores ao lado."} /> : r.gestor ? (
              <TabelaResponsiva rotulo="Ranking de vendas" className="table-wrap"><table data-testid="metas-tabela">
                <thead><tr><th>#</th><th>Vendedor</th><th>Vendido e % da meta</th><th className="r">Positivação</th><th className="r">Mix</th><th className="r">Novos</th>{verComissao && <th className="r">Comissão prevista</th>}</tr></thead>
                <tbody>
                  {r.ranking.map((l) => {
                    const det = l.detalhe; // nulo = sem permissão para ver os valores deste vendedor: só a posição e o percentual
                    const v = det?.metas.find((m) => m.tipo === "valor");
                    const pos = det?.metas.find((m) => m.tipo === "positivacao");
                    const pct = Math.min(100, l.pct_vendas ?? 0);
                    return (
                      <tr key={l.vendedor_id} data-testid="metas-linha" aria-selected={l.vendedor_id === sel} style={{ cursor: "pointer" }} {...linhaClicavel(() => setSel(l.vendedor_id))}>
                        <td><span className={`rank-n ${l.posicao === 1 ? "p1" : ""}`}>{l.posicao}</span></td>
                        <td><b>{l.nome}</b></td>
                        <td>
                          <div className="cell-bar" style={{ minWidth: 190 }}>
                            <div className="l">{det ? <><b className="num">{brl(det.valor)}</b><span>{l.pct_vendas != null && v?.meta ? `${l.pct_vendas}% de ${brl(v.meta)}` : "sem meta de valor"}</span></> : <b className="num">{l.pct_vendas != null ? `${l.pct_vendas}% da meta` : "—"}</b>}</div>
                            {(v?.meta || (!det && l.pct_vendas != null)) && <div className={`mt-track s ${v?.situacao === "abaixo" ? "w" : "ok"}`} role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={l.pct_vendas ?? 0} aria-label={`Vendas de ${l.nome}`}><i style={{ transform: `scaleX(${pct / 100})` }} /><span className="ritmo" style={{ left: `${r.esperado_pct}%` }} /></div>}
                          </div>
                        </td>
                        <td className="r num">{det && det.carteira > 0 ? `${Math.round((Number(pos?.realizado ?? 0) * 100) / det.carteira)}%` : "—"}</td>
                        <td className="r num">{cota(l, "mix")}</td>
                        <td className="r num">{cota(l, "novos")}</td>
                        {verComissao && <td className="r num"><b>{det?.comissao_prevista != null ? brl(det.comissao_prevista) : "—"}</b></td>}
                      </tr>
                    );
                  })}
                  {r.equipe && (
                    <tr data-testid="metas-equipe"><td /><td><b>Equipe</b></td><td className="num"><b>{brl(r.equipe.realizado)}</b> <span className="muted">· {r.equipe.pct != null ? `${r.equipe.pct}% de ${brl(r.equipe.meta)}` : "sem meta"}</span></td>
                      <td className="r num"><b>{r.equipe.carteira > 0 ? `${Math.round((r.equipe.positivados * 100) / r.equipe.carteira)}%` : "—"}</b></td><td className="r num">—</td><td className="r num">—</td>{verComissao && <td className="r num"><b>{brl(r.equipe.comissao_prevista)}</b></td>}</tr>
                  )}
                </tbody>
              </table></TabelaResponsiva>
            ) : <div className="mt-rank">{r.ranking.map((l) => <LinhaDoRanking key={l.vendedor_id} l={l} />)}</div>}
            <p className="crm-dica">Comissão prevista = regra do cadastro do vendedor aplicada às vendas do mês até hoje, com os bônus por meta. É uma projeção, não o fechamento.{!verComissao && " A comissão dos vendedores é exibida apenas com a permissão «Ver comissões de todos»."}</p>
          </div>
          {atual ? <FormMetas vendedor={{ id: atual.vendedor_id, nome: atual.nome }} mes={mes} podeEditar={podeEditar} onSalvo={() => void qc.invalidateQueries({ queryKey: ["crm"] })} /> : (
            <div className="card pn-card"><h3>Metas do vendedor</h3><p className="crm-vazio"><Sparkle className="ic" /> Selecione um vendedor no ranking.</p></div>
          )}
        </div>
      )}</CorpoDaLista>
    </div>
  );
}
