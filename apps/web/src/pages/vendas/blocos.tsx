import { useLinhasComId } from "../../lib/useLinhasComId";
import { msgErroLocal } from "../../lib/erro";
import { useConfigGerais } from "../../lib/gerais";
import { unitario } from "../itens/comum";
// Blocos do formulário de Vendas (orçamento e venda): linhas de item e pagamento.
import type { Schemas } from "@nitrous/api-client";
import { Money, Plus, Rows, Trash } from "@phosphor-icons/react";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { brl } from "../../lib/format";
import { ativosOuAtual } from "../../lib/listas-apoio";
import { api, useCan } from "../../lib/session";
import { Field, Select, ThAcoes } from "../../ui/ui";
import { contasDoPlano, OQUE, useFinPlano } from "../financeiro/comum";
import { descontoTexto, ErroCondicoes, simularCondicao, useCondicoes } from "../financeiro/condicoes";
import { ErroApoio, opcoesFalharam } from "../../ui/ErroCarregar";
import { hoje, somaDias } from "./comum";
import { ValeCodigo } from "./Vales";
import { EscolherLote, resumoLotes, useSugestaoLotes } from "../estoque/loteComum";
import { contaEmbalagem, precoDaEmbalagem, SeletorEmbalagem, type Embalagem } from "../itens/embalagens";
import { apiNum, n2, parseNum, qtd } from "../../lib/numeros";
import { adicionarLinha, cronograma, manterPlano, qtdBase, seguirPlanoAvista, sub, type Linha, type ParcelaF } from "./blocos-calculo";
import { radiosTeclado } from "../../ui/useAbasTeclado";
import { CelulaProduto } from "../../ui/LinhaProduto";

// As contas puras (sub, cronograma, adicionarLinha) e os tipos Linha/ParcelaF moram em ./blocos-calculo.ts (carregam no Node, TEST-90); quem importa de «./blocos» não muda.
export { adicionarLinha, cronograma, qtdBase, sub, type Linha, type ParcelaF };

type Info = Schemas["ItemParaVendaInfo"];

/** ORC-03: a linha fechada sempre conta; a opcional só depois de aceita (o mesmo critério do servidor). */
export const contaNoTotal = (l: Linha) => !l.opcional || l.opcional_aceito === true;

/** O que muda na linha ao escolher a embalagem (ou a unidade base, com `undefined`): o preço da embalagem ou o da unidade na tabela. */
export function trocaEmbalagem(l: Linha, e: Pick<Embalagem, "id" | "sigla" | "fator" | "preco_venda"> | undefined): Partial<Linha> {
  const precoUnidade = parseNum(l.precos.find((p) => p.tabela_id === l.tabela_id)?.valor ?? (l.embalagem ? "" : l.valor_unit));
  return e ? { embalagem: { id: e.id, sigla: e.sigla, fator: parseNum(e.fator) }, valor_unit: precoDaEmbalagem(e, precoUnidade), lotes: undefined } : { embalagem: undefined, valor_unit: unitario(precoUnidade), lotes: undefined };
}

/** Preço em cada tabela, saldo e variações na loja do documento (TROCA-LOJA-63); sem ela, a da sessão. */
export async function infoItem(id: string, loja?: string): Promise<Info> {
  return api.call(api.client.GET("/vendas/item/{id}", { params: { path: { id }, query: { loja_id: loja } } }));
}

export function linhaDe(info: Info, extra: Partial<Linha> = {}): Linha {
  const padrao = info.precos.find((p) => p.padrao) ?? info.precos[0];
  return {
    item_id: info.id,
    tipo: info.tipo as "produto",
    nome: info.pai_id ? info.nome.replace(new RegExp(` - ${info.variacao}$`), "") : info.nome,
    codigo: info.codigo,
    foto_id: info.foto_id,
    unidade: info.unidade,
    variacao: info.variacao,
    variacoes: info.variacoes,
    precos: info.precos,
    estoque: info.estoque,
    reservado: info.reservado,
    detalhes: "",
    quantidade: "1",
    tabela_id: padrao?.tabela_id ?? "",
    valor_unit: unitario(padrao?.valor ?? "0"),
    desconto: "",
    desconto_tipo: "valor",
    controla_lote: info.controla_lote,
    ...extra,
  };
}

/** Tabela editável das linhas de produto ou serviço de um documento. */
const AlternativasDaLinha = lazy(() => import("./alternativas"));

export function LinhasTabela({
  rows,
  tipo,
  travado,
  erros,
  set,
  remover,
  trocarVariacao,
  trocarTabela,
  promo,
  trocarItem,
  opcionais = false,
  esperar,
}: {
  /** ORC-03: mostra a caixa «Opcional» em cada linha (só no orçamento) */
  opcionais?: boolean;
  rows: { l: Linha; i: number; idLinha: string }[];
  tipo: "produto" | "servico";
  travado: boolean;
  erros: Record<string, string>;
  set: (i: number, patch: Partial<Linha>) => void;
  remover: (i: number) => void;
  trocarVariacao: (i: number, itemID: string) => void;
  trocarTabela: (i: number, tabela: string) => void;
  /** OE-22: promoção e cupom da linha (calculados pelo servidor); o subtotal já sai com eles */
  promo?: (i: number) => { origem: string; desconto: number; cupom: number } | undefined;
  /** ALT-01: troca a linha por um item alternativo com saldo, mantendo a quantidade. */
  trocarItem?: (i: number, itemID: string) => void;
  /** EST-08: linha sem saldo oferece «Avisar quando chegar» (lista de espera do produto). */
  esperar?: (i: number) => void;
}) {
  // erro-silencioso: só a precisão de exibição (sem ela vale 2 casas); a linha é repetida e uma faixa por linha seria ruído
  const { data: gerais } = useConfigGerais();
  const casasValores = gerais?.casas_valores ?? 2;
  const [escolhendo, setEscolhendo] = useState<number | null>(null);
  const alvo = escolhendo !== null ? rows.find((r) => r.i === escolhendo)?.l : undefined;
  return (
    <div className="table-wrap">
      <table aria-label={tipo === "produto" ? "Produtos da venda" : "Serviços da venda"} className="itab linhas-cartoes">
        <thead>
          <tr>
            <th>{tipo === "produto" ? "Produto" : "Serviço"}</th>
            <th>{tipo === "produto" ? "Variação / detalhes" : "Detalhes"}</th>
            <th className="r">Quant.</th>
            <th>Tipo</th>
            <th className="r">Valor</th>
            <th>Desconto</th>
            <th className="r">Subtotal</th>
            <ThAcoes rotulo="Remover" />
          </tr>
        </thead>
        <tbody>
          {rows.map(({ l, i, idLinha }) => {
            const semSaldo = l.tipo === "produto" && qtdBase(l) > parseNum(l.estoque);
            return (
              <tr key={idLinha}>
                <td className="nome" data-label="Item">
                  <CelulaProduto foto={l.foto_id}>
                    <b>{l.nome}</b>
                    <small>
                      {l.codigo}
                      {l.tipo === "produto" && (
                        <span className={`estq ${semSaldo ? "neg" : ""}`}>
                          {" "}
                          · estoque {qtd(l.estoque)} {l.unidade}
                          {parseNum(l.reservado ?? "0") !== 0 && <span className={parseNum(l.estoque) - parseNum(l.reservado ?? "0") < 0 ? "estq neg" : undefined} data-testid="disponivel-linha"> · disponível {qtd(String(parseNum(l.estoque) - parseNum(l.reservado ?? "0")))} {l.unidade}</span>}
                        </span>
                      )}
                    </small>
                  </CelulaProduto>
                  {l.tipo === "produto" && trocarItem && !travado && <Suspense fallback={null}><AlternativasDaLinha itemId={l.item_id} quantidade={qtdBase(l)} nome={l.nome} travado={travado} trocar={(alt) => trocarItem(i, alt)} /></Suspense>}
                  {opcionais && (
                    <label className="opc-linha">
                      <input type="checkbox" checked={!!l.opcional} onChange={(e) => set(i, { opcional: e.target.checked, opcional_aceito: null })} disabled={travado} />
                      <span>Opcional</span>
                      {l.opcional && l.opcional_aceito === true && <em>aceito pelo cliente</em>}
                    </label>
                  )}
                  {semSaldo && esperar && (
                    <button type="button" className="btn sm espera-btn" onClick={() => esperar(i)} data-testid="linha-espera" aria-label={`Avisar quando ${l.nome} chegar`}>
                      Avisar quando chegar
                    </button>
                  )}
                  {l.tipo === "produto" && l.controla_lote && l.variacoes.length === 0 && <LoteDaLinha l={l} travado={travado} erro={erros[`itens.${i}.lotes`]} abrir={() => setEscolhendo(i)} />}
                </td>
                <td data-label="Detalhes">
                  {l.variacoes.length > 0 && (
                    <select className="var-sel" value={l.item_id} onChange={(e) => trocarVariacao(i, e.target.value)} aria-label={`Variação de ${l.nome}`} disabled={travado}>
                      {l.variacoes.map((v) => (
                        <option key={v.item_id} value={v.item_id}>
                          {v.variacao} ({qtd(v.estoque)})
                        </option>
                      ))}
                    </select>
                  )}
                  <input className="cell txt" value={l.detalhes} onChange={(e) => set(i, { detalhes: e.target.value })} placeholder="—" aria-label={`Detalhes de ${l.nome}`} disabled={travado} style={l.variacoes.length ? { marginTop: 4 } : undefined} />
                </td>
                <td className="r" data-label="Quantidade">
                  <input className={`cell num ${erros[`itens.${i}.quantidade`] ? "invalid" : ""}`} inputMode={gerais?.casas_quantidades === 0 ? "numeric" : "decimal"} value={l.quantidade} onChange={(e) => set(i, { quantidade: e.target.value, ...(l.lotes?.length ? { lotes: undefined } : {}) })} aria-label={`Quantidade de ${l.nome}`} disabled={travado} />
                  {l.tipo === "produto" && (
                    <>
                      <SeletorEmbalagem itemId={l.item_id} uso="venda" valor={l.embalagem ? l.embalagem.id || "gravada" : ""} fator={l.embalagem?.fator} sigla={l.embalagem?.sigla} base={l.unidade} rotulo={l.nome} disabled={travado} aoMudar={(e) => set(i, trocaEmbalagem(l, e))} />
                      {l.embalagem && (
                        <span className="emb-conta" data-testid="conta-embalagem">
                          {contaEmbalagem(l.embalagem, l.quantidade, l.unidade)} saem do estoque
                        </span>
                      )}
                      {(erros[`itens.${i}.embalagem_id`] ?? erros[`itens.${i}.fator`]) && <span className="emb-conta neg">{erros[`itens.${i}.embalagem_id`] ?? erros[`itens.${i}.fator`]}</span>}
                    </>
                  )}
                </td>
                <td data-label="Tipo">
                  <select className="var-sel" value={l.tabela_id} onChange={(e) => trocarTabela(i, e.target.value)} aria-label={`Tipo (valor de venda) de ${l.nome}`} disabled={travado}>
                    {l.precos.map((p) => (
                      <option key={p.tabela_id} value={p.tabela_id}>
                        {p.nome}
                      </option>
                    ))}
                  </select>
                </td>
                <td className="r" data-label="Valor">
                  <input className="cell num" inputMode="decimal" value={l.valor_unit} onChange={(e) => set(i, { valor_unit: e.target.value, manual: true, origem: undefined })} onBlur={(e) => e.target.value && set(i, { valor_unit: unitario(e.target.value, casasValores) })} aria-label={`Valor de ${l.nome}`} disabled={travado} />
                  {l.origem && <small className="muted preco-origem" data-testid="preco-origem">{l.origem}</small>}
                  {promo?.(i)?.desconto ? (
                    <small className="muted preco-origem" data-testid="promocao-origem">
                      {promo(i)!.origem} · − {brl(promo(i)!.desconto)}
                    </small>
                  ) : null}
                  {promo?.(i)?.cupom ? (
                    <small className="muted preco-origem" data-testid="cupom-linha">
                      Cupom · − {brl(promo(i)!.cupom)}
                    </small>
                  ) : null}
                </td>
                <td data-label="Desconto">
                  <div className="desc-cell">
                    <input className={`cell num ${erros[`itens.${i}.desconto`] ? "invalid" : ""}`} inputMode="decimal" value={l.desconto} onChange={(e) => set(i, { desconto: e.target.value })} aria-label={`Desconto de ${l.nome}`} disabled={travado} />
                    <button type="button" aria-pressed={l.desconto_tipo === "valor"} onClick={() => set(i, { desconto_tipo: "valor" })} disabled={travado}>
                      R$
                    </button>
                    <button type="button" aria-pressed={l.desconto_tipo === "percentual"} onClick={() => set(i, { desconto_tipo: "percentual" })} disabled={travado}>
                      %
                    </button>
                  </div>
                </td>
                <td className="r num" data-label="Subtotal">{brl(Math.max(0, sub(l) - (promo?.(i)?.desconto ?? 0) - (promo?.(i)?.cupom ?? 0)))}</td>
                <td data-label="Remover">
                  {!travado && (
                    <button className="icon-btn rm" onClick={() => remover(i)} aria-label={`Remover ${l.nome}`}>
                      <Trash className="ic" />
                    </button>
                  )}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
      {alvo && escolhendo !== null && <EscolherLote open onClose={() => setEscolhendo(null)} itemId={alvo.item_id} nome={alvo.nome} quantidade={alvo.quantidade} inicial={alvo.lotes} onUsar={(ls) => set(escolhendo, { lotes: ls })} />}
    </div>
  );
}

/** OE-26: o lote da linha: o escolhido ou a sugestão do FEFO (ou FIFO) do produto; toque para escolher outro. */
function LoteDaLinha({ l, travado, erro, abrir }: { l: Linha; travado: boolean; erro?: string; abrir: () => void }) {
  const escolhido = !!l.lotes?.length;
  // erro-silencioso: só sugere o lote; sem a sugestão a linha diz «Lote: automático» e o servidor escolhe (FEFO/FIFO) ao gravar
  const sug = useSugestaoLotes(l.item_id, l.quantidade, !escolhido);
  const auto = (sug.data?.lotes ?? []).filter((x) => parseNum(x.sugerido) > 0).map((x) => ({ codigo: x.codigo, quantidade: x.sugerido }));
  const texto = escolhido ? resumoLotes(l.lotes!) : auto.length ? resumoLotes(auto) : "automático";
  return (
    <>
      <button type="button" className={`lote-chip ${erro || (!escolhido && sug.data?.aviso) ? "erro" : ""}`} onClick={abrir} disabled={travado} data-testid="lote-da-linha" aria-label={`Lote de ${l.nome}: ${texto}. Escolher lote`}>
        Lote: {texto}
      </button>
      <span className="lote-nota">{erro ?? (escolhido ? "Escolhido por você." : sug.data?.aviso ? sug.data.aviso : auto.length > 1 ? `Sugerido por ${sug.data?.saida === "fifo" ? "FIFO" : "FEFO"}; sem saldo no primeiro, divide em ${auto.length} lotes.` : auto.length ? `Sugerido por ${sug.data?.saida === "fifo" ? "FIFO" : "FEFO"}. Toque para escolher outro.` : "")}</span>
    </>
  );
}

// ---------- Pagamento ----------

type Formas = Schemas["FormaPagamento"][] | undefined;

type DadosPagamento = { condicao: string; condicao_pagamento_id?: string | null; parcelas: { vencimento: string; valor: string; forma_id?: string | null; observacao: string; vale_codigo?: string | null; desconto_pct?: string | null; desconto_ate?: string | null; plano_conta_id?: string | null; plano_conta_nome?: string }[] };

/** Estado do bloco "Pagamento" (à vista ou parcelado) e o que ele manda para a API. */
export function usePagamento(total: number, formas: Formas, novo: boolean, opts?: { aceitaVale?: boolean; cliente?: string; emissao?: string }, dataBase = hoje()) {
  const aceitaVale = !!opts?.aceitaVale;
  const cliente = opts?.cliente;
  const [gerarCond, setGerarCond] = useState(true);
  const [cond, setCond] = useState<"avista" | "parcelado">("avista");
  const [forma, setForma] = useState("");
  const [venc, setVenc] = useState(dataBase);
  const [obsParc, setObsParc] = useState("");
  const [nParc, setNParc] = useState("2");
  const [intervalo, setIntervalo] = useState("30");
  const [parcelas, setParcelas] = useState<ParcelaF[]>([]);
  const idsParcelas = useLinhasComId();
  const [valeAvista, setValeAvista] = useState("");
  // Plano de contas por parcela (opcional). Só quem enxerga o plano escolhe; quem não enxerga grava de volta o que veio.
  const can = useCan();
  const vePlano = can("financeiro.receber.ver") || can("financeiro.pagar.ver") || can("financeiro.auxiliares.ver");
  const plano = useFinPlano({ enabled: vePlano });
  const contasReceita = contasDoPlano(plano.data, "receber");
  const [planoAvista, setPlanoAvista] = useState({ id: "", nome: "" });
  const herdado = useRef<string | null>(null); // conta do à vista que as parcelas herdaram (veja seguirPlanoAvista)
  /** Parcelas novas: conservam as contas que já tinham; as que nascem de um parcelamento vindo do à vista herdam a dele. */
  const gerarCom = (novas: ParcelaF[]) => {
    if (!parcelas.length) herdado.current = planoAvista.id;
    const avista = herdado.current === null ? undefined : planoAvista; // lido agora: a função do setParcelas só roda depois
    setParcelas((antes) => manterPlano(novas, antes, avista));
  };
  /** As contas para escolher; a que a parcela já tem continua na lista mesmo inativa. */
  const opcoesPlano = (id?: string, nome?: string) => [
    ...contasReceita.map((c) => ({ value: c.id, label: `${c.codigo} - ${c.nome}` })),
    ...(id && !contasReceita.some((c) => c.id === id) ? [{ value: id, label: nome || "Conta escolhida" }] : []),
  ];
  const PLANO_PADRAO = "Vendas de produtos (padrão)";
  // OE-11: condição de pagamento escolhida (gera as parcelas; o usuário ainda edita parcela a parcela)
  const condicoes = useCondicoes();
  const emissao = opts?.emissao || dataBase;
  const [condicaoId, setCondicaoId] = useState("");
  const [condOrigem, setCondOrigem] = useState("");
  const [condErro, setCondErro] = useState("");
  const [descAvista, setDescAvista] = useState<{ pct: string; ate: string } | null>(null);
  const editou = useRef(false); // parcelas mexidas à mão ou vindas do documento: a condição não as regera sozinha
  const manual = useRef(false); // a pessoa escolheu (ou limpou) a condição: nenhum padrão a troca
  const padraoFeito = useRef(false);
  const aplicarCondicao = async (id: string, origem = "") => {
    setCondicaoId(id);
    setCondOrigem(origem);
    setCondErro("");
    editou.current = false;
    if (!id) return setDescAvista(null);
    setGerarCond(true);
    if (!(total > 0)) return;
    try {
      const r = await simularCondicao(id, apiNum(n2(total)) ?? "", emissao);
      if (!r.valida) return setCondErro(r.mensagem ?? "A condição não fecha para este total.");
      const ps: ParcelaF[] = r.parcelas.map((p) => ({ vencimento: p.vencimento, valor: n2(p.valor), forma_id: forma, observacao: "", vale_codigo: "", desconto_pct: p.desconto_pct ?? undefined, desconto_ate: p.desconto_ate ?? undefined }));
      if (ps.length === 1) {
        setCond("avista");
        setVenc(ps[0].vencimento);
        setDescAvista(ps[0].desconto_pct && ps[0].desconto_ate ? { pct: ps[0].desconto_pct, ate: ps[0].desconto_ate } : null);
        const [antiga] = parcelas; // a primeira parcela vira o à vista: a conta escolhida nela vai junto
        if (antiga?.plano_conta_id) setPlanoAvista((a) => (a.id ? a : { id: antiga.plano_conta_id!, nome: antiga.plano_conta_nome ?? "" }));
        setParcelas([]);
      } else {
        setCond("parcelado");
        setDescAvista(null);
        gerarCom(ps);
      }
    } catch (e) {
      setCondErro(msgErroLocal(e, "Não foi possível gerar as parcelas."));
    }
  };
  // total ou data do documento mudaram: a condição escolhida (e ainda não editada à mão) refaz as parcelas
  useEffect(() => {
    if (!condicaoId || editou.current) return;
    const t = setTimeout(() => void aplicarCondicao(condicaoId, condOrigem), 300);
    return () => clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- reaplica a condição só quando muda o total ou a emissão; trocar a condição já aplica na hora
  }, [total, emissao]);
  // documento novo: a condição padrão da empresa vem escolhida (o do cliente, quando houver, passa na frente)
  useEffect(() => {
    if (!novo || padraoFeito.current || manual.current || !condicoes.data) return;
    padraoFeito.current = true;
    const p = condicoes.data.find((c) => c.padrao && c.ativa);
    if (p && !condicaoId) void aplicarCondicao(p.id, "Padrão da empresa");
    // eslint-disable-next-line react-hooks/exhaustive-deps -- condição padrão uma vez, quando as condições chegam
  }, [condicoes.data, novo]);
  useEffect(() => {
    if (novo && !forma && formas) setForma(formas.find((f) => f.ativo)?.id ?? "");
  }, [formas, forma, novo]);
  // troca: a devolução manda para cá com o vale já preenchido na URL
  const [valeTroca] = useState(() => new URLSearchParams(window.location.search));
  useEffect(() => {
    const vale = valeTroca.get("vale");
    if (!novo || !vale || !formas || !aceitaVale) return;
    const fv = formas.find((f) => f.tipo === "vale");
    if (fv) (setForma(fv.id), setValeAvista(vale));
  }, [formas, novo, valeTroca, aceitaVale]);
  const ehVale = (fid: string) => formas?.find((f) => f.id === fid)?.tipo === "vale";
  // venda aberta a partir da troca (VALE-02): o rascunho nasce sem itens, com o vale ligado a uma parcela de R$ 0,00.
  // Com os itens escolhidos, o vale cobre até o seu saldo e o resto vai em outra forma de pagamento.
  const [valeTrocaCod, setValeTrocaCod] = useState("");
  const [saldoTroca, setSaldoTroca] = useState<number | null>(null);
  useEffect(() => {
    if (!valeTrocaCod) return;
    let vivo = true;
    api.call(api.client.GET("/vales-compra/codigo/{codigo}", { params: { path: { codigo: valeTrocaCod } } })).then((v) => vivo && setSaldoTroca(parseNum(v.saldo) || 0), () => vivo && setSaldoTroca(null));
    return () => { vivo = false; };
  }, [valeTrocaCod]);
  useEffect(() => {
    if (!valeTrocaCod || saldoTroca === null || !(total > 0) || !formas) return;
    const fv = formas.find((f) => f.tipo === "vale");
    const outra = formas.find((f) => f.ativo && f.tipo !== "vale");
    if (!fv) return;
    editou.current = true;
    manual.current = true;
    if (total <= saldoTroca || !outra) {
      setCond("avista");
      setForma(fv.id);
      setValeAvista(valeTrocaCod);
      setParcelas([]);
      return;
    }
    setCond("parcelado");
    setCondicaoId("");
    gerarCom([
      { vencimento: venc, valor: n2(saldoTroca), forma_id: fv.id, observacao: "", vale_codigo: valeTrocaCod },
      { vencimento: venc, valor: n2(total - saldoTroca), forma_id: outra.id, observacao: "", vale_codigo: "" },
    ]);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- só ao mudar o total, o saldo do vale da troca ou as formas
  }, [total, saldoTroca, valeTrocaCod, formas]);
  const somaParc = parcelas.reduce((s, p) => s + (parseNum(p.valor) || 0), 0);
  const gerarParcelas = () => {
    editou.current = true; // "Gerar parcelas" é o parcelamento igual de sempre: sai da condição
    manual.current = true;
    setCondicaoId("");
    setCondErro("");
    gerarCom(cronograma(total, parseNum(nParc) || 2, parseNum(intervalo) || 30, venc, forma));
  };
  const escolherParcelado = () => {
    setCond("parcelado");
    if (!parcelas.length) return gerarParcelas();
    const anterior = herdado.current; // lido agora: a função do setParcelas só roda depois
    if (anterior !== null) herdado.current = planoAvista.id;
    setParcelas((ps) => seguirPlanoAvista(ps, anterior, planoAvista));
  };
  return {
    somaParc,
    parcelas,
    condicaoId,
    /** O cliente tem condição padrão: preenche, a menos que a pessoa já tenha escolhido outra. */
    padraoDoCliente(id: string) {
      if (!novo || manual.current || !id || id === condicaoId || !condicoes.data?.some((c) => c.id === id)) return;
      padraoFeito.current = true;
      void aplicarCondicao(id, "Padrão deste cliente");
    },
    /** Preenche o estado com o que veio da API (edição). */
    carregar(d: DadosPagamento) {
      setGerarCond(d.condicao !== "sem");
      if (d.condicao !== "sem") setCond(d.condicao as "avista");
      editou.current = true; // o documento já tem as parcelas: só uma nova escolha da condição as refaz
      manual.current = true;
      setCondicaoId(d.condicao_pagamento_id ?? "");
      if (d.parcelas.length === 1 && d.parcelas[0].desconto_pct && d.parcelas[0].desconto_ate) setDescAvista({ pct: d.parcelas[0].desconto_pct, ate: d.parcelas[0].desconto_ate });
      if (d.parcelas[0]) {
        setVenc(d.parcelas[0].vencimento);
        setForma(d.parcelas[0].forma_id ?? "");
        setObsParc(d.parcelas[0].observacao);
        setValeAvista(d.parcelas[0].vale_codigo ?? "");
        setPlanoAvista({ id: d.parcelas[0].plano_conta_id ?? "", nome: d.parcelas[0].plano_conta_nome ?? "" });
      }
      if (d.parcelas.length === 1 && d.parcelas[0].vale_codigo && !(Number(d.parcelas[0].valor) > 0)) setValeTrocaCod(d.parcelas[0].vale_codigo);
      if (d.condicao === "parcelado") setParcelas(d.parcelas.map((p) => ({ vencimento: p.vencimento, valor: n2(p.valor), forma_id: p.forma_id ?? "", observacao: p.observacao, vale_codigo: p.vale_codigo ?? "", desconto_pct: p.desconto_pct ?? undefined, desconto_ate: p.desconto_ate ?? undefined, plano_conta_id: p.plano_conta_id ?? undefined, plano_conta_nome: p.plano_conta_nome })));
    },
    /** Condição e parcelas no formato da API. */
    corpo(): { condicao: "sem" | "avista" | "parcelado"; condicao_pagamento_id?: string; parcelas: Schemas["ParcelaPedidoInput"][] } {
      const condicao = !gerarCond ? "sem" : cond;
      return {
        condicao,
        condicao_pagamento_id: condicao === "sem" ? undefined : condicaoId || undefined,
        parcelas: condicao === "sem" ? [] : condicao === "avista" ? [{ vencimento: venc, valor: apiNum(n2(total)), forma_id: forma || undefined, observacao: obsParc, vale_codigo: aceitaVale && ehVale(forma) ? valeAvista || undefined : undefined, desconto_pct: descAvista?.pct, desconto_ate: descAvista?.ate, plano_conta_id: planoAvista.id || undefined }] : parcelas.map((p) => ({ vencimento: p.vencimento, valor: apiNum(p.valor), forma_id: p.forma_id || undefined, observacao: p.observacao, vale_codigo: aceitaVale && ehVale(p.forma_id) ? p.vale_codigo || undefined : undefined, desconto_pct: p.desconto_pct, desconto_ate: p.desconto_ate, plano_conta_id: p.plano_conta_id || undefined })),
      };
    },
    secao(travado: boolean, erros: Record<string, string>, ajuda: string) {
      const temDesc = parcelas.some((p) => p.desconto_pct && p.desconto_ate);
      return (
        <section className={`fsec reveal ${travado ? "travada" : ""}`} id="p-pag">
          <header>
            <h2>Pagamento</h2>
            <p>{ajuda}</p>
          </header>
          {valeTrocaCod && saldoTroca !== null && (
            <p className={total > saldoTroca ? "erro-txt" : "muted"} role="status" data-testid="aviso-vale-troca">
              Vale {valeTrocaCod} da troca: saldo <b className="num">{brl(saldoTroca)}</b>.
              {total > saldoTroca ? ` O vale cobre ${brl(saldoTroca)}; o restante (${brl(total - saldoTroca)}) vai em outra forma de pagamento.` : " Cobre o total da venda."}
            </p>
          )}
          <label className="ck">
            <input type="checkbox" checked={gerarCond} onChange={(e) => setGerarCond(e.target.checked)} disabled={travado} /> Gerar condições de pagamento
            <small className="muted"> · desmarque para salvar sem parcelas</small>
          </label>
          {gerarCond && (
            <>
              {((condicoes.data?.length ?? 0) > 0 || opcoesFalharam(condicoes)) && (
                <div className="fgrid g4" style={{ marginTop: 12 }}>
                  <Field label="Condição de pagamento" span={2} error={condErro || erros.condicao_pagamento_id} hint={condicaoId ? `${condOrigem ? `${condOrigem}. ` : ""}As parcelas vêm da condição; você ainda pode editar uma a uma.` : "Sem condição, as parcelas são iguais por intervalo, como sempre."}>
                    {condicoes.data && (
                      <Select
                        value={condicaoId}
                        onChange={(e) => ((manual.current = true), void aplicarCondicao(e.target.value))}
                        placeholder="Sem condição (parcelas iguais)"
                        options={(condicoes.data ?? []).filter((c) => c.ativa || c.id === condicaoId).map((c) => ({ value: c.id, label: c.nome }))}
                        aria-label="Condição de pagamento"
                        data-testid="condicao-pagamento"
                        disabled={travado}
                      />
                    )}
                    <ErroCondicoes />
                  </Field>
                </div>
              )}
              <div className="type-pick" style={{ gridTemplateColumns: "repeat(2, minmax(0, 1fr))", maxWidth: 560, marginTop: 12 }} role="radiogroup" aria-label="Condição de pagamento" {...radiosTeclado()}>
                <button type="button" role="radio" aria-checked={cond === "avista"} onClick={() => setCond("avista")} disabled={travado}>
                  <Money className="ic" />
                  <b>À vista</b>
                  <small>Um pagamento só, no vencimento</small>
                </button>
                <button type="button" role="radio" aria-checked={cond === "parcelado"} data-so-foco={parcelas.length === 0 ? "" : undefined} onClick={escolherParcelado} disabled={travado}>
                  <Rows className="ic" />
                  <b>Parcelado</b>
                  <small>Divide o total em várias parcelas</small>
                </button>
              </div>
              {vePlano && <ErroApoio consultas={[[plano, OQUE.plano]]} />}
              {cond === "avista" ? (
                <div className="fgrid g4">
                  <Field label="Vencimento" req>
                    <input type="date" value={venc} onChange={(e) => (setVenc(e.target.value), setDescAvista(null))} aria-label="Vencimento" disabled={travado} />
                  </Field>
                  <Field label="Valor" hint={descAvista ? `Desconto se pagar ${descontoTexto(descAvista.pct, descAvista.ate)}` : undefined}>
                    <input className="num" value={brl(total)} readOnly aria-label="Valor da parcela" />
                  </Field>
                  <Field label="Forma de pagamento">
                    <Select value={forma} onChange={(e) => setForma(e.target.value)} placeholder="Escolha" options={ativosOuAtual(formas, forma).map((f) => ({ value: f.id, label: f.nome }))} aria-label="Forma de pagamento" disabled={travado} />
                  </Field>
                  <Field label="Observação">
                    <input value={obsParc} onChange={(e) => setObsParc(e.target.value)} aria-label="Observação da parcela" disabled={travado} />
                  </Field>
                  {vePlano && (
                    <Field label="Plano de contas" span={2} error={erros["parcelas.0.plano_conta_id"]}>
                      <Select value={planoAvista.id} onChange={(e) => setPlanoAvista({ id: e.target.value, nome: "" })} placeholder={PLANO_PADRAO} options={opcoesPlano(planoAvista.id, planoAvista.nome)} aria-label="Plano de contas" data-testid="plano-parcela" disabled={travado} />
                    </Field>
                  )}
                  {aceitaVale && ehVale(forma) && (
                    <Field label="Código do vale-compra" req error={erros["parcelas.0.vale_codigo"]} span={2}>
                      <ValeCodigo valor={valeAvista} onChange={setValeAvista} cliente={cliente} erro={erros["parcelas.0.vale_codigo"]} disabled={travado} />
                    </Field>
                  )}
                </div>
              ) : (
                <>
                  <div className="fgrid g4">
                    <Field label="Forma de pagamento">
                      <Select value={forma} onChange={(e) => setForma(e.target.value)} placeholder="Escolha" options={(formas ?? []).filter((f) => f.ativo).map((f) => ({ value: f.id, label: f.nome }))} aria-label="Forma de pagamento" disabled={travado} />
                    </Field>
                    <Field label="Intervalo (dias)">
                      <input className="num" inputMode="numeric" value={intervalo} onChange={(e) => setIntervalo(e.target.value)} aria-label="Intervalo" disabled={travado} />
                    </Field>
                    <Field label="Nº de parcelas" req>
                      <input className="num" inputMode="numeric" value={nParc} onChange={(e) => setNParc(e.target.value)} aria-label="Número de parcelas" disabled={travado} />
                    </Field>
                    <Field label="Data da 1ª parcela" req>
                      <input type="date" value={venc} onChange={(e) => setVenc(e.target.value)} aria-label="Data da 1ª parcela" disabled={travado} />
                    </Field>
                  </div>
                  {!travado && (
                    <button className="btn" type="button" onClick={gerarParcelas} style={{ marginTop: 8 }} data-testid="gerar-parcelas">
                      Gerar parcelas
                    </button>
                  )}
                  {parcelas.length > 0 && (
                    <div className="table-wrap" style={{ marginTop: 12 }}>
                      <table aria-label="Parcelas da venda" className="itab linhas-cartoes">
                        <thead>
                          <tr>
                            <th>Parcela</th>
                            <th>Vencimento</th>
                            <th className="r">Valor</th>
                            {temDesc && <th>Desconto se pagar</th>}
                            <th>Forma de pagamento</th>
                            {vePlano && <th>Plano de contas</th>}
                            <th>Observação</th>
                            <ThAcoes rotulo="Remover" />
                          </tr>
                        </thead>
                        <tbody>
                          {parcelas.map((p, k) => {
                            const up = (patch: Partial<ParcelaF>) => {
                              editou.current = true;
                              // o desconto nunca vale depois do vencimento: mover o vencimento para antes encurta a janela
                              const ate = patch.vencimento && p.desconto_ate && p.desconto_ate > patch.vencimento ? { desconto_ate: patch.vencimento } : {};
                              setParcelas(parcelas.map((x, j) => (j === k ? { ...x, ...patch, ...ate } : x)));
                            };
                            return (
                              <tr key={idsParcelas.chave(k)}>
                                <td data-label="Parcela">
                                  {k + 1}/{parcelas.length}
                                </td>
                                <td data-label="Vencimento">
                                  <input type="date" className="cell" style={{ width: 150, textAlign: "left" }} value={p.vencimento} onChange={(e) => up({ vencimento: e.target.value })} aria-label={`Vencimento da parcela ${k + 1}`} disabled={travado} />
                                </td>
                                <td className="r" data-label="Valor">
                                  <input className="cell num" inputMode="decimal" value={p.valor} onChange={(e) => up({ valor: e.target.value })} aria-label={`Valor da parcela ${k + 1}`} disabled={travado} />
                                </td>
                                {temDesc && (
                                  <td data-label="Desconto se pagar" className="muted">
                                    {descontoTexto(p.desconto_pct, p.desconto_ate)}
                                  </td>
                                )}
                                <td data-label="Forma de pagamento">
                                  <select className="var-sel" value={p.forma_id} onChange={(e) => up({ forma_id: e.target.value })} aria-label={`Forma da parcela ${k + 1}`} disabled={travado}>
                                    <option value="">—</option>
                                    {(formas ?? []).map((f) => (
                                      <option key={f.id} value={f.id}>
                                        {f.nome}
                                      </option>
                                    ))}
                                  </select>
                                  {aceitaVale && ehVale(p.forma_id) && <ValeCodigo valor={p.vale_codigo} onChange={(v) => up({ vale_codigo: v })} cliente={cliente} erro={erros[`parcelas.${k}.vale_codigo`]} disabled={travado} />}
                                </td>
                                {vePlano && (
                                  <td data-label="Plano de contas">
                                    <select className="var-sel" value={p.plano_conta_id ?? ""} onChange={(e) => up({ plano_conta_id: e.target.value || undefined, plano_conta_nome: undefined })} aria-label={`Plano de contas da parcela ${k + 1}`} disabled={travado}>
                                      <option value="">{PLANO_PADRAO}</option>
                                      {opcoesPlano(p.plano_conta_id, p.plano_conta_nome).map((c) => (
                                        <option key={c.value} value={c.value}>
                                          {c.label}
                                        </option>
                                      ))}
                                    </select>
                                    {erros[`parcelas.${k}.plano_conta_id`] && <small className="err">{erros[`parcelas.${k}.plano_conta_id`]}</small>}
                                  </td>
                                )}
                                <td data-label="Observação">
                                  <input className="cell txt" value={p.observacao} onChange={(e) => up({ observacao: e.target.value })} aria-label={`Observação da parcela ${k + 1}`} disabled={travado} />
                                </td>
                                <td data-label="Remover">
                                  {!travado && (
                                    <button className="icon-btn rm" onClick={() => ((editou.current = true), setParcelas(idsParcelas.remover(parcelas, k)))} aria-label={`Remover parcela ${k + 1}`}>
                                      <Trash className="ic" />
                                    </button>
                                  )}
                                </td>
                              </tr>
                            );
                          })}
                        </tbody>
                      </table>
                    </div>
                  )}
                  {!travado && (
                    <button className="btn ghost" type="button" style={{ marginTop: 8 }} onClick={() => ((editou.current = true), setParcelas([...parcelas, ...manterPlano([{ vencimento: somaDias(parcelas.at(-1)?.vencimento ?? venc, 0, 1), valor: "", forma_id: forma, observacao: "", vale_codigo: "" }], [], herdado.current === null ? undefined : planoAvista)]))}>
                      <Plus className="ic" />
                      Adicionar parcela
                    </button>
                  )}
                  {(erros.parcelas || (parcelas.length > 0 && Math.abs(somaParc - total) > 0.009)) && (
                    <small className="err" style={{ display: "block", marginTop: 8 }}>
                      {erros.parcelas ?? `A soma das parcelas (${brl(somaParc)}) é diferente do total (${brl(total)}).`}
                    </small>
                  )}
                </>
              )}
            </>
          )}
          {erros.condicao && <small className="err">{erros.condicao}</small>}
        </section>
      );
    },
  };
}
