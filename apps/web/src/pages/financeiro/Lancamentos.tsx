import { msgErroComPasso, msgErroSimples } from "../../lib/erro";
import { doEndereco } from "../../lib/filtro-endereco";
import { RodapePaginacao } from "../../ui/Paginacao";
import { useDebounced, useDebouncedValor, usePaginaQueReinicia } from "../../lib/debounce";
import { BotaoAdicionarIA, guardarRascunho } from "./AdicionarIA";
import { useRegistrosPorPagina } from "../../lib/gerais";
import type { Schemas } from "@nitrous/api-client";
import { ArrowsLeftRight, CheckCircle, DotsThree, Envelope, Eye, FileArrowUp, Funnel, MagnifyingGlass, PencilSimple, Plus, QrCode, Repeat, ShoppingCart, ShoppingBag, Trash, Wallet, X } from "@phosphor-icons/react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { brl, iniciaisAttrs, plural } from "../../lib/format";
import { api, useCan, useMe } from "../../lib/session";
import { Brl, Empty, Field, Input, Modal, Popover, Select, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { gatilhoMais } from "../../ui/GatilhoMais";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroOpcoes } from "../../ui/ErroCarregar";
import { AnelPorcento } from "../../ui/AnelPorcento";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { LinkLinha } from "../../ui/LinkLinha";
import { useModoUI } from "../../shell/modo-ui";
import { TabelaResponsiva, col5Cel } from "../../ui/ListaCartoes";
import { useColunasLista, type ColunaOpcional } from "../../ui/useColunasLista";
import { EnviarBoletoModal } from "./BoletoEnvio";
import { PixModal } from "./Pix";
import { AjusteMassaModal, DuplicarModal } from "./AjusteMassa";
import { ItemNotaServico } from "./EmitirNotaServico";
import { ClassificacaoLinhas, classificacaoParaApi, classificacaoVazia, somaJuros, type Classificacao } from "./BaixaClassificacao";
import { contasDoPlano, ItensImpressao, dataBRd, EntidadeEscolhida, ENTIDADES, errosDe, FinTabs, hoje, periodoDoMes, OQUE, PeriodoPicker, RECEBIDO, naMaquininha, ROTA, StatusSelo, TITULO, useFinContas, useFinFormas, useFinPlano, useFinSituacoes, VazioPeriodo, type EntidadeTipo, type Lanc, type Periodo, type Tipo } from "./comum";
import { CampoPlanoConta, CamposConta } from "./CamposConta";
import { n2, numeroAte, parseNum } from "../../lib/numeros";
import { FiltroCampoExtra, useCamposExtras, type FiltroCampo } from "../cadastros/FiltroCampoExtra";
import { useCentros } from "../../lib/listas-apoio";
import { cabecalhoIdempotencia, useIntencao } from "../../lib/idempotencia";
import { useCodigoGerente } from "../../ui/CodigoGerenteModal";
import { RAIZ_CAMADA, useIrParaErro } from "../../lib/ir-para-erro";
import { dataIsoValida } from "../../lib/validacao";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";

type Cartao = { quantidade: number; valor: string };
const CARTOES: { chave: "total" | "vencidos" | "vencem_hoje" | "a_vencer" | "pagos"; status: string; titulo: (t: Tipo) => string; sub: (t: Tipo) => string; cor: string }[] = [
  { chave: "total", status: "", titulo: () => "Total do período", sub: (t) => (t === "pagar" ? "pagamentos do período" : "recebimentos do período"), cor: "neutro" },
  { chave: "vencidos", status: "atrasado", titulo: () => "Vencidos", sub: () => "em atraso", cor: "vermelho" },
  { chave: "vencem_hoje", status: "vencem_hoje", titulo: () => "Vencem hoje", sub: () => "até o fim do dia", cor: "laranja" },
  { chave: "a_vencer", status: "a_vencer", titulo: () => "A vencer", sub: () => "ainda no prazo", cor: "azul" },
  { chave: "pagos", status: "confirmado", titulo: (t) => (t === "pagar" ? "Pagos" : "Recebidos"), sub: () => "confirmados no período", cor: "verde" },
];

/** Colunas da lista de lançamentos: nos cartões (celular) e na tabela do tablet, o que for prioridade 3 fica só no detalhe. */
const COLUNAS_LANC = (tipo: Tipo): ColunaOpcional[] => [
  { id: "selecao", label: "Seleção", prioridade: 1, papel: "selecao" },
  { id: "numero", label: "Nº", prioridade: 2 },
  { id: "descricao", label: "Descrição", prioridade: 1 },
  { id: "entidade", label: tipo === "pagar" ? "Fornecedor" : "Cliente", prioridade: 1 },
  { id: "plano", label: "Plano de contas", prioridade: 3, desligada: true },
  { id: "forma", label: "Pagamento", prioridade: 3 },
  { id: "data", label: "Data", prioridade: 1 },
  { id: "competencia", label: "Competência", prioridade: 3, desligada: true },
  { id: "compensacao", label: "Compensação", prioridade: 3, desligada: true },
  { id: "nfe", label: "NF-e", prioridade: 3 },
  { id: "situacao", label: "Situação", prioridade: 1 },
  { id: "valor", label: "Valor", prioridade: 1 },
  { id: "loja", label: "Loja", prioridade: 3, desligada: true },
  { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
];

type Busca = { numero: string; descricao: string; plano: string; centro: string; forma: string; conta: string; situacao: string; valorDe: string; valorAte: string; nfe: string; nfse: string; entidadeTipo: EntidadeTipo; entidadeId: string; entidadeNome: string; campo: FiltroCampo | null; loja: string };
const BUSCA_VAZIA = (t: Tipo): Busca => ({ numero: "", descricao: "", plano: "", centro: "", forma: "", conta: "", situacao: "", valorDe: "", valorAte: "", nfe: "", nfse: "", entidadeTipo: t === "pagar" ? "fornecedor" : "cliente", entidadeId: "", entidadeNome: "", campo: null, loja: "" });

export function LancamentosLista({ tipo }: { tipo: Tipo }) {
  const registrosPorPagina = useRegistrosPorPagina();
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const nav = useNavigate();
  const modo = useModoUI();
  const me = useMe();
  const { confirm, node } = useConfirm();
  const { ver: verColuna, colunas, menu: menuColunas } = useColunasLista(`fin-${tipo}-colunas`, COLUNAS_LANC(tipo));
  // "Ver no financeiro" (venda ou compra) chega com ?origem=venda&origem_id=...: só as contas daquele documento, sem limite de período
  const [doc, setDoc] = useState(() => {
    const p = new URLSearchParams(location.search);
    const origem = p.get("origem"), id = p.get("origem_id");
    return origem && id ? { origem, id } : null;
  });
  // «Ver títulos» e «Cobrar» do aging chegam com ?pessoa_id=...&pessoa_nome=...(&tipo=funcionario)(&status=atrasado): só as contas daquela pessoa, sem limite de período
  const [pessoa] = useState(() => {
    const p = new URLSearchParams(location.search);
    const id = p.get("pessoa_id");
    return id ? { id, nome: p.get("pessoa_nome") ?? "", status: p.get("status") ?? "", funcionario: p.get("tipo") === "funcionario" } : null;
  });
  // CEL-03: o Início do celular chega com ?status=vencem_hoje|atrasado (em atraso vale em todo o período) e, se for o caso, &loja=
  const [statusDoEndereco] = useState(() => doEndereco("status"));
  const [periodo, setPeriodo] = useState<Periodo>(doc || pessoa || statusDoEndereco ? { de: "", ate: "", rotulo: "Todo o período" } : periodoDoMes());
  const [q, setQ] = useState("");
  const busca = useDebouncedValor(q, 250);
  const [status, setStatus] = useState(pessoa?.status ?? statusDoEndereco);
  const [avancada, setAvancada] = useState(false);
  const intencaoLote = useIntencao();
  const { comGerente: comGerenteLote, node: gerenteLote } = useCodigoGerente();
  const buscaInicial = (): Busca => (pessoa ? { ...BUSCA_VAZIA(tipo), entidadeTipo: pessoa.funcionario ? "funcionario" : BUSCA_VAZIA(tipo).entidadeTipo, entidadeId: pessoa.id, entidadeNome: pessoa.nome } : { ...BUSCA_VAZIA(tipo), loja: doEndereco("loja") });
  const [form, setForm] = useState<Busca>(buscaInicial);
  const [filtro, setFiltro] = useState<Busca>(buscaInicial);
  const [page, setPage] = usePaginaQueReinicia(busca); // volta à 1 junto com a busca atrasada, sem consulta com a página velha
  const [sel, setSel] = useState<string[]>([]);
  const [baixar, setBaixar] = useState<Lanc | null>(null);
  const [pix, setPix] = useState<Lanc | null>(null);
  const [boletoEnvio, setBoletoEnvio] = useState<{ id: string; numero: number }[] | null>(null);
  const [ajuste, setAjuste] = useState(false);
  const [dup, setDup] = useState<Lanc | null>(null);
  const plano = useFinPlano();
  const centros = useCentros();
  const formas = useFinFormas();
  const contas = useFinContas();
  const situacoes = useFinSituacoes();
  const base = ROTA[tipo] as "/financeiro/contas-a-pagar";
  // contas fixas que já chegaram na data de gerar entram em Contas a pagar ao abrir a tela
  useEffect(() => {
    if (tipo === "pagar" && can("financeiro.pagar.criar")) {
      api
        .call(api.client.POST("/financeiro/contas-fixas/gerar"))
        .then((r) => {
          if (r.gerados > 0) qc.invalidateQueries({ queryKey: [tipo] });
        })
        .catch((e) => toast(msgErroComPasso(e, "Não foi possível gerar as contas fixas de hoje.", "Abra a tela novamente para uma nova tentativa."), "erro"));
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- gera as contas fixas uma vez por tipo; can e qc não podem repetir o POST
  }, [tipo]);
  // o valor vai como foi digitado: o servidor lê o número em português («1.000» é mil, «1,5» é um e meio)
  const camposExtras = useCamposExtras("lancamento", !!filtro.campo);
  const paramCampo = (c: FiltroCampo | null) => (c && c.valor ? { campo_extra: c.id, valor_extra: c.valor } : {});
  // os filtros da tela; a lista e as sugestões da busca partem deles
  const filtros = () => ({
    status: (status || undefined) as never,
    de: periodo.de || undefined,
    ate: periodo.ate || undefined,
    origem: (doc?.origem || undefined) as never,
    origem_id: doc?.id || undefined,
    loja_id: filtro.loja || undefined,
    numero: filtro.numero ? Number(filtro.numero) : undefined,
    descricao: filtro.descricao || undefined,
    plano_conta_id: filtro.plano || undefined,
    centro_custo_id: filtro.centro || undefined,
    forma_pagamento_id: filtro.forma || undefined,
    conta_bancaria_id: filtro.conta || undefined,
    situacao_id: filtro.situacao || undefined,
    valor_de: filtro.valorDe ? String(parseNum(filtro.valorDe)) : undefined,
    valor_ate: filtro.valorAte ? String(parseNum(filtro.valorAte)) : undefined,
    nfe: filtro.nfe || undefined,
    nfse: filtro.nfse || undefined,
    pessoa_id: filtro.entidadeTipo !== "funcionario" ? filtro.entidadeId || undefined : undefined,
    funcionario_id: filtro.entidadeTipo === "funcionario" ? filtro.entidadeId || undefined : undefined,
    ...paramCampo(filtro.campo),
  });
  const consultar = (texto: string | undefined, page: number, per_page: number, signal?: AbortSignal) =>
    api.call(api.client.GET(base, { params: { query: { ...filtros(), q: texto, page, per_page } }, signal }));
  const lista = useQuery({
    queryKey: [tipo, "lista", busca, status, filtro, periodo.de, periodo.ate, page, doc, registrosPorPagina],
    queryFn: () => consultar(busca || undefined, page, registrosPorPagina),
    placeholderData: keepPreviousData,
  });
  const itens = lista.data?.items ?? [];
  const resumo = lista.data?.resumo;
  const totalNum = parseNum(resumo?.total.valor ?? "0");
  const recarregar = () => {
    qc.invalidateQueries({ queryKey: [tipo] });
    qc.invalidateQueries({ queryKey: ["fin-contas"] });
  };
  const rotulo = tipo === "pagar" ? "pagamento" : "recebimento";

  const excluir = async (ids: string[]) => {
    if (!(await confirm(`Excluir ${ids.length === 1 ? `o ${rotulo}` : `${ids.length} lançamentos`}?`, "Esta ação não pode ser desfeita. Lançamentos com baixa exigem o cancelamento prévio da confirmação.", "Excluir", true))) return;
    try {
      const r = await api.call(api.client.POST(`${base}/excluir` as "/financeiro/contas-a-pagar/excluir", { body: { ids } }));
      toast(`${r.afetados} ${plural(r.afetados, "excluído", "excluídos")}`);
      setSel([]);
      recarregar();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  };
  const baixarLote = async () => {
    if (!(await confirm(`Baixar ${sel.length} ${plural(sel.length, "lançamento", "lançamentos")}?`, `O saldo inteiro de cada um será ${tipo === "pagar" ? "pago" : "recebido"} hoje, na forma e na conta de cada lançamento. Os já quitados são ignorados.`, "Baixar"))) return;
    try {
      const corpo = { ids: sel, data: hoje() };
      const enviar = (b: typeof corpo & { confirmar_cobranca_na_maquininha?: boolean }) =>
        // o código fica fora da intenção: quem perdeu a resposta repete com a mesma chave e não paga de novo
        comGerenteLote((codigo_gerente) =>
          intencaoLote(b, (chave) => api.call(api.client.POST(`${base}/baixar-lote` as "/financeiro/contas-a-pagar/baixar-lote", { params: { header: cabecalhoIdempotencia(chave) }, body: { ...b, codigo_gerente } }))),
        );
      const r = await naMaquininha(confirm, (confirmar) => enviar(confirmar ? { ...corpo, confirmar_cobranca_na_maquininha: true } : corpo));
      if (!r) return;
      toast(`${r.baixados} ${plural(r.baixados, "baixado", "baixados")}${r.ignorados ? ` · ${r.ignorados} ${plural(r.ignorados, "já estava quitado", "já estavam quitados")}` : ""}`);
      setSel([]);
      recarregar();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  };
  const estornar = async (l: Lanc) => {
    if (!(await confirm("Cancelar a confirmação?", `As baixas do lançamento nº ${l.numero} serão estornadas e ele volta a ficar em aberto.`, "Cancelar confirmação", true))) return;
    try {
      await api.call(api.client.POST(`${base}/{id}/cancelar-confirmacao` as "/financeiro/contas-a-pagar/{id}/cancelar-confirmacao", { params: { path: { id: l.id } }, body: {} }));
      toast("Confirmação cancelada");
      recarregar();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  };
  const cancelar = async (l: Lanc) => {
    if (!(await confirm(`Cancelar o lançamento nº ${l.numero}?`, "O lançamento é removido dos totais, mas permanece no histórico.", "Cancelar lançamento", true))) return;
    try {
      await api.call(api.client.POST(`${base}/{id}/cancelar` as "/financeiro/contas-a-pagar/{id}/cancelar", { params: { path: { id: l.id } } }));
      toast("Lançamento cancelado");
      recarregar();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  };
  const duplicar = (l: Lanc) => setDup(l);
  const ajustarEmMassa = () => {
    if (sel.length === 0) return toast("Marque na lista os lançamentos a ajustar.");
    setAjuste(true);
  };
  const podeAjustar = can(`financeiro.${tipo}.editar`);

  const podeBaixar = can("financeiro.baixar");
  const podeEnviarBoleto = tipo === "receber" && can("financeiro.boletos.editar") && can("financeiro.receber.ver");
  const contasSel = () => itens.filter((c) => sel.includes(c.id)).map((c) => ({ id: c.id, numero: c.numero }));
  const aplicar = () => (setFiltro(form), setPage(1), setAvancada(false));
  const limpar = () => (setForm(BUSCA_VAZIA(tipo)), setFiltro(BUSCA_VAZIA(tipo)), setPage(1));
  const filtrando = JSON.stringify(filtro) !== JSON.stringify(BUSCA_VAZIA(tipo));

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>{TITULO[tipo]}</h1>
        </div>
        <div className="actions">
          {tipo === "pagar" && (
            <Link to="/financeiro/contas-fixas" className="btn">
              <Repeat className="ic" />
              Contas fixas
            </Link>
          )}
          <Popover
            align="right"
            trigger={gatilhoMais()}
          >
            {(close) => (
              <>
                <Link to="/financeiro/transferencia" className="it" onClick={close}>
                  <ArrowsLeftRight className="ic" />
                  Transferir entre contas
                </Link>
                <Link to="/financeiro/conciliacao" search={{ importar: "1" } as never} className="it" onClick={close}>
                  <FileArrowUp className="ic" />
                  Importar extrato
                </Link>
                {can(`financeiro.${tipo}.criar`) && (
                  <Link to={`${ROTA[tipo]}/importar` as "/financeiro/contas-a-pagar/novo"} className="it" onClick={close} data-testid="importar-planilha">
                    <FileArrowUp className="ic" />
                    Importar planilha
                  </Link>
                )}
                {podeAjustar && (
                  <button className="it" onClick={() => (close(), ajustarEmMassa())} data-testid="ajustar-em-massa">
                    <PencilSimple className="ic" />
                    Ajustar em massa
                  </button>
                )}
              </>
            )}
          </Popover>
          {menuColunas}
          <PeriodoPicker valor={periodo} onChange={(p) => (setPeriodo(p), setPage(1))} proximo />
          {can(`financeiro.${tipo}.criar`) && <BotaoAdicionarIA tipo={tipo} onPronto={(r) => (guardarRascunho(tipo, r), nav({ to: `${ROTA[tipo]}/novo` }))} />}
          {can(`financeiro.${tipo}.criar`) && (
            <Link to={`${ROTA[tipo]}/novo`} className="btn primary" data-testid="novo-lancamento">
              <Plus className="ic" />
              {tipo === "pagar" ? "Nova conta a pagar" : "Nova conta a receber"}
            </Link>
          )}
        </div>
      </div>
      <FinTabs />

      <div className="fin-cards reveal" role="group" aria-label="Resumo do período">
        {CARTOES.map((c) => {
          const dado: Cartao | undefined = resumo?.[c.chave];
          const valor = parseNum(dado?.valor ?? "0");
          const pct = c.chave === "total" ? 100 : totalNum > 0 ? (valor / totalNum) * 100 : 0;
          return (
            <button key={c.chave} className={`fin-card ${c.cor} ${status === c.status && c.status !== "" ? "on" : ""}`} onClick={() => (setStatus(status === c.status ? "" : c.status), setPage(1))} data-testid={`cartao-${c.chave}`} aria-pressed={status === c.status && c.status !== ""}>
              <div className="tx">
                <span>{c.titulo(tipo)}</span>
                <b className="num"><Brl v={valor} /></b>
                <small>
                  {c.sub(tipo)} · {dado?.quantidade ?? 0}
                </small>
              </div>
              <AnelPorcento pct={pct} className="ring" />
            </button>
          );
        })}
      </div>

      <div className="toolbar reveal">
        <CampoBusca
          valor={q} aoMudar={setQ} rotulo="Buscar lançamento" data-testid="busca-lancamento" placeholder="Descrição, nome, nº ou NF-e"
          sugestoes={{
            buscar: async (t, signal) => (await consultar(t, 1, MAX_SUGESTOES, signal)).items ?? [],
            linha: (l) => ({
              titulo: l.descricao,
              detalhe: [`nº ${l.numero}`, l.entidade_nome, `vencimento ${dataBRd(l.vencimento)}`].filter(Boolean).join(" · "),
              colunas: [{ titulo: "Valor", valor: brl(l.valor) }],
            }),
            abrir: (l) => nav({ to: `${ROTA[tipo]}/$id`, params: { id: l.id } }),
          }}
        />
        <button className={`chip ${filtrando ? "on" : ""}`} onClick={() => setAvancada(!avancada)} aria-expanded={avancada}>
          <Funnel className="ic" />
          Busca avançada
        </button>
        {doc && (
          <button className="chip on" onClick={() => (setDoc(null), setPeriodo(periodoDoMes()), setPage(1))} data-testid="filtro-origem">
            <X className="ic" />
            Só as contas {{ venda: "da venda", compra: "da compra", devolucao: "da devolu\u00e7\u00e3o", devolucao_compra: "da devolução ao fornecedor" }[doc.origem] ?? "do documento"}
          </button>
        )}
        {(filtrando || status) && (
          <button className="chip" onClick={() => (limpar(), setStatus(""))}>
            <X className="ic" />
            Limpar filtros
          </button>
        )}
      </div>

      {avancada && (
        <div className="fin-busca reveal">
          <ErroApoio consultas={[[plano, OQUE.plano], [situacoes, OQUE.situacoes], [contas, OQUE.contas], [centros, OQUE.centros], [formas, OQUE.formas], [camposExtras, "os campos personalizados"]]} />
          <div className="fgrid g4">
            <Field label="Código">
              <Input inputMode="numeric" value={form.numero} onChange={(e) => setForm({ ...form, numero: e.target.value })} />
            </Field>
            <Field label="Descrição" span={2}>
              <Input value={form.descricao} onChange={(e) => setForm({ ...form, descricao: e.target.value })} />
            </Field>
            <CampoPlanoConta valor={form} onChange={setForm} contas={contasDoPlano(plano.data, tipo)} />
            <Field label="Entidade">
              <Select value={form.entidadeTipo} onChange={(e) => setForm({ ...form, entidadeTipo: e.target.value as EntidadeTipo, entidadeId: "", entidadeNome: "" })} options={ENTIDADES} />
            </Field>
            <Field como="grupo" label={ENTIDADES.find((x) => x.value === form.entidadeTipo)?.label ?? "Pessoa"} span={2}>
              <EntidadeEscolhida
                tipo={form.entidadeTipo}
                escolhida={form.entidadeId ? { nome: form.entidadeNome } : null}
                onPick={(p) => setForm({ ...form, entidadeId: p.id, entidadeNome: p.nome })}
                onLimpar={() => setForm({ ...form, entidadeId: "", entidadeNome: "" })}
                rotulo="Limpar"
              />
            </Field>
            <CamposConta
              valor={form}
              onChange={setForm}
              situacoes={(situacoes.data ?? []).map((s) => ({ value: s.id, label: s.nome }))}
              contas={contas.data?.items ?? []}
              centros={centros.data ?? []}
              formas={formas.data ?? []}
              rotuloForma={tipo === "pagar" ? "Forma de pagamento" : "Forma de recebimento"}
              nfse={tipo === "receber"}
            />
            {(me.data?.lojas.length ?? 0) > 1 && (
              <Field label="Loja">
                <Select value={form.loja} onChange={(e) => setForm({ ...form, loja: e.target.value })} options={[{ value: "", label: me.data?.loja_atual?.nome ?? "Loja atual" }, ...(me.data?.lojas ?? []).filter((l) => l.id !== me.data?.loja_atual?.id).map((l) => ({ value: l.id, label: l.nome })), { value: "todas", label: "Todas as lojas" }]} aria-label="Loja" data-testid="filtro-loja" />
              </Field>
            )}
            <FiltroCampoExtra entidade="lancamento" todos ligado={avancada} valor={form.campo} onChange={(campo) => setForm({ ...form, campo })} />
          </div>
          <div className="acts">
            <button className="btn ghost" onClick={limpar}>
              Limpar
            </button>
            <button className="btn primary" onClick={aplicar}>
              Buscar
            </button>
          </div>
        </div>
      )}

      {sel.length > 0 && modo !== "celular" && (
        <div className="fin-sel reveal" role="status">
          <b>{sel.length}</b> {plural(sel.length, "selecionado", "selecionados")}
          <div className="btns">
            {podeBaixar && (
              <button className="btn" onClick={baixarLote} data-testid="baixar-lote">
                <CheckCircle className="ic" />
                Baixar
              </button>
            )}
            {podeAjustar && (
              <button className="btn" onClick={ajustarEmMassa} data-testid="ajustar-lote">
                <PencilSimple className="ic" />
                Ajustar
              </button>
            )}
            {podeEnviarBoleto && (
              <button className="btn" onClick={() => setBoletoEnvio(contasSel())} data-testid="enviar-boleto-lote">
                <Envelope className="ic" />
                Enviar boleto
              </button>
            )}
            {can(`financeiro.${tipo}.excluir`) && (
              <button className="btn danger" onClick={() => excluir(sel)}>
                <Trash className="ic" />
                Excluir
              </button>
            )}
            <button className="btn ghost" onClick={() => setSel([])}>
              Limpar seleção
            </button>
          </div>
        </div>
      )}

      <AvisoAtualizar q={lista} />

      <CorpoDaLista
        q={lista}
        oque="os lançamentos"
        vazio={itens.length === 0 ? (
          status || filtrando || busca ? (
            <Empty icon={<MagnifyingGlass className="ic" />} title="Nada encontrado" text="Altere os filtros ou o período para ver outros lançamentos." />
          ) : (
            <VazioPeriodo
              periodo={periodo}
              ultimoEm={lista.data?.ultimo_em}
              oque={rotulo}
              artigo="o"
              onVer={setPeriodo}
              icon={<Wallet className="ic" />}
              acao={
                can(`financeiro.${tipo}.criar`) && (
                  <Link to={`${ROTA[tipo]}/novo`} className="btn primary">
                    <Plus className="ic" />
                    {tipo === "pagar" ? "Nova conta a pagar" : "Nova conta a receber"}
                  </Link>
                )
              }
            />
          )
        ) : null}
      >
        <>
          <TabelaResponsiva rotulo={TITULO[tipo]} className="table-wrap reveal" reiniciar={`${tipo}${busca}${status}${page}`} colunas={colunas} lote={{ quantidade: sel.length, limpar: () => setSel([]), acoes: (podeBaixar || podeAjustar || podeEnviarBoleto || can(`financeiro.${tipo}.excluir`)) ? (
            <Popover
              align="right"
              trigger={gatilhoMais({ rotulo: "Ações", testid: "lote-acoes", classe: "btn" })}
            >
              {(close) => (
                <>
                  {podeBaixar && (
                    <button className="it" onClick={() => (close(), baixarLote())} data-testid="baixar-lote">
                      <CheckCircle className="ic" />
                      Baixar
                    </button>
                  )}
                  {podeAjustar && (
                    <button className="it" onClick={() => (close(), ajustarEmMassa())} data-testid="ajustar-lote">
                      <PencilSimple className="ic" />
                      Ajustar em massa
                    </button>
                  )}
                  {podeEnviarBoleto && (
                    <button className="it" onClick={() => (close(), setBoletoEnvio(contasSel()))} data-testid="enviar-boleto-lote">
                      <Envelope className="ic" />
                      Enviar boleto
                    </button>
                  )}
                  {can(`financeiro.${tipo}.excluir`) && (
                    <button className="it" style={{ color: "var(--danger)" }} onClick={() => (close(), excluir(sel))}>
                      <Trash className="ic" />
                      Excluir
                    </button>
                  )}
                </>
              )}
            </Popover>
          ) : null }}>
            <table>
              <thead>
                <tr>
                  <th style={{ width: 36 }}>
                    <input type="checkbox" aria-label="Selecionar todos" checked={sel.length === itens.length && itens.length > 0} onChange={(e) => setSel(e.target.checked ? itens.map((c) => c.id) : [])} />
                  </th>
                  {verColuna("numero") && <th>Nº</th>}
                  {verColuna("descricao") && <th>Descrição</th>}
                  {verColuna("entidade") && <th>{tipo === "pagar" ? "Fornecedor" : "Cliente"}</th>}
                  {verColuna("plano") && <th>Plano de contas</th>}
                  {verColuna("forma") && <th className={col5Cel(4)}>Pagamento</th>}
                  {verColuna("data") && <th>Data</th>}
                  {verColuna("competencia") && <th>Competência</th>}
                  {verColuna("compensacao") && <th>Compensação</th>}
                  {verColuna("nfe") && <th>NF-e</th>}
                  {verColuna("situacao") && <th>Situação</th>}
                  {verColuna("valor") && <th className="r">Valor</th>}
                  {verColuna("loja") && <th>Loja</th>}
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {itens.map((l, k) => (
                  <tr key={l.id} style={{ ["--i" as string]: k }} className={sel.includes(l.id) ? "sel" : ""} {...linhaClicavel(() => nav({ to: `${ROTA[tipo]}/$id`, params: { id: l.id } }), { href: `${ROTA[tipo]}/${l.id}` })} data-testid="linha-lancamento">
                    <td>
                      <input type="checkbox" aria-label={`Selecionar lançamento ${l.numero}`} checked={sel.includes(l.id)} onChange={(e) => setSel(e.target.checked ? [...sel, l.id] : sel.filter((x) => x !== l.id))} />
                    </td>
                    {verColuna("numero") && <td className="mono"><LinkLinha href={`${ROTA[tipo]}/${l.id}`}>{l.numero}</LinkLinha></td>}
                    {verColuna("descricao") && (
                      <td>
                        <div className="fin-desc">
                          {l.origem === "venda" && <ShoppingCart className="ic" aria-label="Originado de uma venda" />}
                          {l.origem === "compra" && <ShoppingBag className="ic" aria-label="Originado de uma compra" />}
                          {l.origem === "conta_fixa" && <Repeat className="ic" aria-label="Conta fixa" />}
                          {l.origem === "transferencia" && <ArrowsLeftRight className="ic" aria-label="Transferência" />}
                          <span>
                            {l.descricao}
                            {l.parcelas > 1 && <small> ({l.parcela}/{l.parcelas})</small>}
                          </span>
                        </div>
                      </td>
                    )}
                    {verColuna("entidade") && (
                      <td>
                        {l.entidade_nome ? (
                          <div className="cell-name" {...iniciaisAttrs(l.entidade_nome)}>
                            <b>{l.entidade_nome}</b>
                            {l.entidade_fantasia && l.entidade_fantasia !== l.entidade_nome && <small>{l.entidade_fantasia}</small>}
                          </div>
                        ) : (
                          <span className="muted">—</span>
                        )}
                      </td>
                    )}
                    {verColuna("plano") && <td>{l.plano_conta_nome ? `${l.plano_conta_codigo} ${l.plano_conta_nome}` : <span className="muted">—</span>}</td>}
                    {verColuna("forma") && <td className={col5Cel(4)}>{l.forma_nome}</td>}
                    {verColuna("data") && <td className="num">{dataBRd(l.vencimento)}</td>}
                    {verColuna("competencia") && <td className="num">{dataBRd(l.competencia)}</td>}
                    {verColuna("compensacao") && <td className="num">{l.data_baixa ? dataBRd(l.data_baixa) : <span className="muted">—</span>}</td>}
                    {verColuna("nfe") && <td className="mono">{l.nfe || <span className="muted">—</span>}</td>}
                    {verColuna("situacao") && (
                      <td>
                        <StatusSelo status={l.status} />
                      </td>
                    )}
                    {verColuna("valor") && (
                      <td className="r num">
                        {brl(l.valor)}
                        {l.status === "parcial" || (l.status === "atrasado" && parseNum(l.valor_pago) > 0) ? <small className="muted" style={{ display: "block" }}>falta {brl(l.saldo)}</small> : null}
                      </td>
                    )}
                    {verColuna("loja") && <td>{l.loja_nome || <span className="muted">—</span>}</td>}
                    <td>
                      <div className="row-act">
                        <Link to={`${ROTA[tipo]}/$id`} params={{ id: l.id }} className="icon-btn" aria-label={`Visualizar lançamento ${l.numero}`}>
                          <Eye className="ic" />
                        </Link>
                        {can(`financeiro.${tipo}.editar`) && !l.travado && l.status !== "cancelado" && l.origem !== "transferencia" && (
                          <Link to={`${ROTA[tipo]}/$id/editar`} params={{ id: l.id }} className="icon-btn" aria-label={`Editar lançamento ${l.numero}`}>
                            <PencilSimple className="ic" />
                          </Link>
                        )}
                        <Popover
                          align="right"
                          trigger={({ toggle, ref, open }) => (
                            <button ref={ref} className="icon-btn" onClick={toggle} aria-expanded={open} aria-label={`Mais ações do lançamento ${l.numero}`}>
                              <DotsThree className="ic" />
                            </button>
                          )}
                        >
                          {(close) => (
                            <>
                              {podeBaixar && l.status !== "confirmado" && l.status !== "cancelado" && l.origem !== "transferencia" && (
                                <button className="it" onClick={() => (close(), setBaixar(l))}>
                                  <CheckCircle className="ic" />
                                  {tipo === "pagar" ? "Baixar pagamento" : "Baixar recebimento"}
                                </button>
                              )}
                              {tipo === "receber" && can("financeiro.receber.ver") && ["em_aberto", "parcial", "atrasado"].includes(l.status) && (
                                <button className="it" onClick={() => (close(), setPix(l))} data-testid="gerar-pix">
                                  <QrCode className="ic" />
                                  Gerar Pix
                                </button>
                              )}
                              {podeEnviarBoleto && ["em_aberto", "parcial", "atrasado"].includes(l.status) && (
                                <button className="it" onClick={() => (close(), setBoletoEnvio([{ id: l.id, numero: l.numero }]))} data-testid="enviar-boleto">
                                  <Envelope className="ic" />
                                  Enviar boleto
                                </button>
                              )}
                              {tipo === "receber" && l.status !== "cancelado" && can("fiscal.nfse.ver") && can("fiscal.nfse.emitir") && can("fiscal.nfse.criar") && can("financeiro.receber.ver") && <ItemNotaServico lancamento={l} close={close} />}
                              {podeBaixar && parseNum(l.valor_pago) > 0 && l.origem !== "transferencia" && (
                                <button className="it" onClick={() => (close(), estornar(l))}>
                                  <X className="ic" />
                                  Cancelar confirmação
                                </button>
                              )}
                              <ItensImpressao tipo={tipo} id={l.id} status={l.status} fechar={close} />
                              {can(`financeiro.${tipo}.criar`) && l.origem !== "nota" && l.origem !== "nfse_recebida" && l.origem !== "venda" && l.origem !== "compra" && l.origem !== "transferencia" && (
                                <button className="it" onClick={() => (close(), duplicar(l))}>
                                  <Plus className="ic" />
                                  Duplicar {rotulo}
                                </button>
                              )}
                              {can(`financeiro.${tipo}.editar`) && l.status !== "cancelado" && parseNum(l.valor_pago) === 0 && l.origem !== "transferencia" && (
                                <button className="it" onClick={() => (close(), cancelar(l))}>
                                  <X className="ic" />
                                  Cancelar {rotulo}
                                </button>
                              )}
                              {can(`financeiro.${tipo}.excluir`) && l.origem !== "transferencia" && (
                                <button className="it" style={{ color: "var(--danger)" }} onClick={() => (close(), excluir([l.id]))}>
                                  <Trash className="ic" />
                                  Excluir
                                </button>
                              )}
                            </>
                          )}
                        </Popover>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
          <RodapePaginacao pagina={page} total={lista.data?.total ?? 0} tamanho={registrosPorPagina} paginar={setPage} nome="lançamentos" extra={<b className="num">{brl(lista.data?.soma)}</b>} botaoClasse="btn ghost" numero esconder="botoes" />
        </>
      </CorpoDaLista>
      {ajuste && <AjusteMassaModal tipo={tipo} ids={sel} onClose={() => setAjuste(false)} onDone={() => (setSel([]), recarregar())} />}
      {dup && <DuplicarModal tipo={tipo} lanc={dup} onClose={() => setDup(null)} onDone={(n) => (setDup(null), recarregar(), nav({ to: `${ROTA[tipo]}/$id/editar`, params: { id: n.id } }))} />}
      {baixar && <BaixaModal tipo={tipo} lanc={baixar} onClose={() => setBaixar(null)} onDone={() => (setBaixar(null), recarregar())} />}
      {boletoEnvio && <EnviarBoletoModal contas={boletoEnvio} onClose={() => setBoletoEnvio(null)} />}
      {pix && <PixModal lancamento={pix} onClose={() => setPix(null)} onBaixar={podeBaixar ? () => (setBaixar(pix), setPix(null)) : undefined} />}
      {node}
      {gerenteLote}
    </>
  );
}

/** Baixa total ou parcial de um lançamento. Valor menor que o saldo = baixa parcial (o resto fica em aberto). */
export function BaixaModal({ tipo, lanc, onClose, onDone }: { tipo: Tipo; lanc: Pick<Lanc, "id" | "numero" | "saldo" | "valor" | "forma_nome" | "descricao"> & { pessoa_id?: string | null }; onClose: () => void; onDone: () => void }) {
  const toast = useToast();
  const formas = useFinFormas();
  const contas = useFinContas();
  const base = ROTA[tipo] as "/financeiro/contas-a-pagar";
  const [f, setF] = useState({ data: hoje(), valor: n2(parseNum(lanc.saldo)), juros: "", multa: "", desconto: "", tarifa: "", forma: "", conta: "", obs: "", excedente: "" });
  // OE-29b: crédito do cliente (adiantamento ou excedente) como forma de pagamento da baixa de uma conta a receber. O saldo é o da empresa toda
  // (VENDAS-CRED-01): a baixa usa o crédito recebido em qualquer loja
  const [comCredito, setComCredito] = useState(false);
  const creditoQ = useQuery({
    enabled: tipo === "receber" && !!lanc.pessoa_id,
    queryKey: ["fin-credito-saldo", lanc.pessoa_id],
    queryFn: () => api.call(api.client.GET("/financeiro/clientes/{id}/credito/saldo", { params: { path: { id: lanc.pessoa_id! } } })),
    retry: false,
  });
  const saldoCredito = parseNum(creditoQ.data?.saldo ?? "0");
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const [classif, setClassif] = useState<Classificacao>(classificacaoVazia);
  const [salvando, setSalvando] = useState(false);
  const intencao = useIntencao();
  const { comGerente, node: gerenteNode } = useCodigoGerente();
  const { confirm, node: confirmacao } = useConfirm();
  const saldo = parseNum(lanc.saldo);
  const parcial = parseNum(f.valor) > 0 && parseNum(f.valor) < saldo;
  const set = (k: keyof typeof f, v: string) => setF({ ...f, [k]: v });
  const rot = RECEBIDO[tipo];
  // OE-17: multa e juros de atraso sugeridos pela política da loja (só conta a receber, e só se a loja ligou). Quem baixa pode editar.
  const tocouEncargos = useRef(false);
  // Espera o usuário parar de digitar (300 ms) e só consulta data e valor válidos; o resultado anterior fica na tela enquanto a nova consulta roda.
  const consulta = useDebounced({ data: f.data, valor: f.valor }, 300);
  const consultaValida = dataIsoValida(consulta.data) && parseNum(consulta.valor) > 0;
  const enc = useQuery({
    enabled: tipo === "receber" && consultaValida,
    queryKey: ["cobranca-encargos", lanc.id, consulta.data, consulta.valor],
    queryFn: () => api.call(api.client.GET("/financeiro/cobranca/contas/{id}/encargos", { params: { path: { id: lanc.id }, query: { data: consulta.data, valor: consulta.valor } } })),
    placeholderData: keepPreviousData,
    retry: false,
  });
  const sugerido = enc.data?.aplicavel && (parseNum(enc.data.multa) > 0 || parseNum(enc.data.juros) > 0) ? enc.data : null;
  // OE-11: desconto por antecipação sugerido (conta a pagar e a receber). Vale até o último dia da janela, que nunca passa do vencimento:
  // depois dele valem os encargos de atraso, nunca os dois. Quem baixa pode editar o campo Desconto.
  const tocouDesconto = useRef(false);
  const descQ = useQuery({
    enabled: consultaValida,
    queryKey: ["desconto-antecipacao", lanc.id, consulta.data, consulta.valor],
    queryFn: () => api.call(api.client.GET("/financeiro/condicoes-pagamento/contas/{id}/desconto", { params: { path: { id: lanc.id }, query: { data: consulta.data, valor: consulta.valor } } })),
    placeholderData: keepPreviousData,
    retry: false,
  });
  const sugDesc = descQ.data?.aplicavel ? descQ.data : null;
  const descPreenchido = useRef(false);
  useEffect(() => {
    if (!descQ.data || tocouDesconto.current) return;
    if (!descQ.data.aplicavel) {
      if (descPreenchido.current) setF((x) => ({ ...x, desconto: "" }));
      descPreenchido.current = false;
      return;
    }
    descPreenchido.current = true;
    setF((x) => ({ ...x, desconto: n2(descQ.data.desconto) }));
  }, [descQ.data]);
  const preenchido = useRef(false); // multa/juros que o sistema colocou nos campos (para limpar só o que ele colocou)
  useEffect(() => {
    if (!enc.data || tocouEncargos.current) return;
    if (!enc.data.aplicavel) {
      if (preenchido.current) setF((x) => ({ ...x, multa: "", juros: "" }));
      preenchido.current = false;
      return;
    }
    const { multa, juros } = enc.data;
    preenchido.current = true;
    setF((x) => ({ ...x, multa: parseNum(multa) > 0 ? n2(multa) : "", juros: parseNum(juros) > 0 ? n2(juros) : "" }));
  }, [enc.data]);
  const valoresLinhas = { juros: somaJuros(f.juros, f.multa), desconto: parseNum(f.desconto), tarifa: parseNum(f.tarifa) };
  const salvar = async () => {
    setErros({});
    setSalvando(true);
    try {
      const body: Schemas["LancamentoBaixaInput"] = comCredito
        ? { data: f.data, valor: f.valor, usar_credito: true, observacao: f.obs || undefined }
        : {
            data: f.data,
            valor: f.valor,
            juros: f.juros || undefined,
            multa: f.multa || undefined,
            desconto: f.desconto || undefined,
            tarifa: f.tarifa || undefined,
            ...classificacaoParaApi(classif, valoresLinhas),
            forma_pagamento_id: f.forma || undefined,
            conta_bancaria_id: f.conta || undefined,
            excedente: f.excedente || undefined,
            observacao: f.obs || undefined,
          };
      const enviar = (b: typeof body) =>
        comGerente((codigo_gerente) =>
          intencao({ id: lanc.id, body: b }, (chave) => api.call(api.client.POST(`${base}/{id}/baixas` as "/financeiro/contas-a-pagar/{id}/baixas", { params: { path: { id: lanc.id }, header: cabecalhoIdempotencia(chave) }, body: { ...b, codigo_gerente } }))),
        );
      const r = await naMaquininha(confirm, (confirmar) => enviar(confirmar ? { ...body, confirmar_cobranca_na_maquininha: true } : body));
      if (!r) return;
      toast(r.saldo === "0.00" ? `Lançamento nº ${lanc.numero} quitado` : `Baixa parcial registrada · restam ${brl(r.saldo)}`);
      onDone();
    } catch (e) {
      setErros(errosDe(e));
      irParaErro();
    } finally {
      setSalvando(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={`${tipo === "pagar" ? "Baixar pagamento" : "Baixar recebimento"} nº ${lanc.numero}`}
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary" onClick={salvar} disabled={salvando} data-testid="confirmar-baixa">
            {parcial ? "Registrar baixa parcial" : "Confirmar baixa"}
          </button>
        </>
      }
    >
      {confirmacao}
      {gerenteNode}
      <p style={{ margin: "0 0 12px", color: "var(--text-2)" }}>
        {lanc.descricao} · total {brl(lanc.valor)} · saldo em aberto <b className="num">{brl(lanc.saldo)}</b>
      </p>
      {erros._ && <div className="note warn">{erros._}</div>}
      {sugerido && (
        <div className="note" data-testid="baixa-encargos">
          Atraso de {sugerido.dias_atraso} {plural(sugerido.dias_atraso, "dia", "dias")}: a política da loja sugere multa de {brl(sugerido.multa)} e juros de {brl(sugerido.juros)}
          {sugerido.teto_aplicado ? " (limitado ao teto)" : ""}. Você pode editar os campos Multa e Juros.
        </div>
      )}
      {sugDesc && (
        <div className="note" data-testid="baixa-desconto-antecipacao">
          Pagamento antecipado: {tipo === "pagar" ? "pago" : "recebido"} até {dataBRd(sugDesc.ate)}, aplica-se o desconto de {numeroAte(Number(sugDesc.percentual), 2)} % ({brl(sugDesc.desconto)}), e o valor {tipo === "pagar" ? "a pagar" : "a receber"} fica {brl(sugDesc.valor_a_pagar)}. Você pode editar o campo Desconto.
        </div>
      )}
      {/* UX-26: sem isto a baixa seguia sem a multa, os juros ou o desconto da política, como se não se aplicassem */}
      <ErroOpcoes q={enc} oque="a multa e os juros sugeridos pela política da loja" />
      <ErroOpcoes q={descQ} oque="o desconto por antecipação sugerido" />
      <ErroOpcoes q={creditoQ} oque="o crédito do cliente" />
      <ErroApoio consultas={[[formas, OQUE.formas], [contas, OQUE.contas]]} />
      {saldoCredito > 0 && (
        <label className="note" style={{ display: "flex", gap: 8, alignItems: "center" }} data-testid="baixa-usar-credito">
          <input type="checkbox" checked={comCredito} onChange={(e) => (setComCredito(e.target.checked), e.target.checked && setF((x) => ({ ...x, valor: n2(Math.min(saldo, saldoCredito)) })))} />
          <span>
            Pagar com o crédito do cliente · saldo <b className="num">{brl(saldoCredito)}</b>. A baixa quita a conta sem movimentar o caixa (o valor já foi registrado no adiantamento).
          </span>
        </label>
      )}
      <div className="fgrid g2">
        <Field label={`Data do ${rot.toLowerCase()}`} req error={erros.data}>
          <Input type="date" value={f.data} onChange={(e) => set("data", e.target.value)} />
        </Field>
        <Field label="Valor para quitação" req error={erros.valor} hint={parcial ? `Baixa parcial: ficam ${brl(saldo - parseNum(f.valor))} em aberto` : undefined}>
          <Input inputMode="decimal" value={f.valor} onChange={(e) => set("valor", e.target.value)} data-testid="baixa-valor" />
        </Field>
        {!comCredito && <>
        <Field label="Juros" error={erros.juros}>
          <Input inputMode="decimal" value={f.juros} onChange={(e) => ((tocouEncargos.current = true), set("juros", e.target.value))} placeholder="0,00" />
        </Field>
        <Field label="Multa" error={erros.multa}>
          <Input inputMode="decimal" value={f.multa} onChange={(e) => ((tocouEncargos.current = true), set("multa", e.target.value))} placeholder="0,00" />
        </Field>
        <Field label="Desconto" error={erros.desconto}>
          <Input inputMode="decimal" value={f.desconto} onChange={(e) => ((tocouDesconto.current = true), set("desconto", e.target.value))} placeholder="0,00" data-testid="baixa-desconto" />
        </Field>
        <Field label="Tarifa bancária" error={erros.tarifa}>
          <Input inputMode="decimal" value={f.tarifa} onChange={(e) => set("tarifa", e.target.value)} placeholder="0,00" data-testid="baixa-tarifa" />
        </Field>
        <Field label="Forma" hint={`Vazio = ${lanc.forma_nome}`} error={erros.forma_pagamento_id}>
          <Select value={f.forma} onChange={(e) => set("forma", e.target.value)} placeholder="A do lançamento" options={(formas.data ?? []).filter((x) => x.ativo).map((x) => ({ value: x.id, label: x.nome }))} />
        </Field>
        <Field label="Conta bancária" error={erros.conta_bancaria_id}>
          <Select value={f.conta} onChange={(e) => set("conta", e.target.value)} placeholder="A do lançamento" options={(contas.data?.items ?? []).filter((x) => x.ativo).map((x) => ({ value: x.id, label: x.nome }))} />
        </Field>
        {tipo === "receber" && !!lanc.pessoa_id && (
          <Field label="Recebido a mais" hint="Convertido em crédito do cliente (não é receita)" error={erros.excedente}>
            <Input inputMode="decimal" value={f.excedente} onChange={(e) => set("excedente", e.target.value)} placeholder="0,00" data-testid="baixa-excedente" />
          </Field>
        )}
        </>}
        <Field label="Observação" span={2}>
          <Input value={f.obs} onChange={(e) => set("obs", e.target.value)} />
        </Field>
      </div>
      {!comCredito && <ClassificacaoLinhas tipo={tipo} valores={valoresLinhas} valor={classif} onChange={setClassif} erros={erros} />}
    </Modal>
  );
}
