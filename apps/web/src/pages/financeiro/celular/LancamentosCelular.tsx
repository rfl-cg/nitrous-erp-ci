// Contas a pagar e a receber no celular (CEL-13A, desenhos `apagar.webp` e `selecao.webp`):
// lista agrupada por data de vencimento (vencidas primeiro, como no computador), busca, pílulas de status com contagem,
// total do filtro, folha de filtros, seleção em lote com pagamento protegido e idempotente, e «Mais ações».
import {
  ArrowsLeftRight,
  CheckCircle,
  DotsThreeVertical,
  Envelope,
  FileArrowUp,
  ListChecks,
  MagnifyingGlass,
  PencilSimple,
  Plus,
  Repeat,
  SlidersHorizontal,
  Sparkle,
  Trash,
  Wallet,
  X,
} from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useMemo, useState } from "react";
import { alternarNaLista } from "../../../lib/alternar-na-lista";
import { useDebouncedValor } from "../../../lib/debounce";
import { brl, plural } from "../../../lib/format";
import { useCentros } from "../../../lib/listas-apoio";
import { OQUE } from "../../../lib/nomes-apoio";
import { parseNum } from "../../../lib/numeros";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { ehListaTexto, usePrefLocal } from "../../../lib/prefs-local";
import { api, useCan } from "../../../lib/session";
import { useListaPaginada } from "../../../lib/useListaPaginada";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { SemConexao } from "../../../ui/celular/Estados";
import { Folha, FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { somar } from "../../../ui/celular/grupos";
import { Linha } from "../../../ui/celular/Linha";
import { BuscaCelular, ListaCelular, porData, TotalDaLista } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo, TopoSelecao } from "../../../ui/celular/Topo";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { Button, Empty, useToast } from "../../../ui/ui";
import { useCamposExtras } from "../../cadastros/FiltroCampoExtra";
import { AdicionarIAModal, guardarRascunho, useRascunhoIA } from "../AdicionarIA";
import { AjusteMassaModal, DuplicarModal } from "../AjusteMassa";
import { EnviarBoletoModal } from "../BoletoEnvio";
import {
  dataBRd,
  periodoDoMes,
  ROTA,
  STATUS,
  TITULO,
  useFinContas,
  useFinFormas,
  useFinPlano,
  useFinSituacoes,
  VazioPeriodo,
  type Lanc,
  type Tipo,
} from "../comum";
import {
  BUSCA_VAZIA,
  COLUNAS_LANC,
  contarFiltrosAtivos,
  montarFiltrosApi,
  STATUS_TOM,
  useAcoesLancamentosLista,
  useEstadoListaLancamentos,
  useGerarContasFixas,
} from "../lancamentos-regras";
import { PixModal } from "../Pix";
import { BaixaFolha } from "./BaixaFolha";
import { FiltroLancamentosCelular } from "./FiltroLancamentosCelular";
import "./financeiro-celular.css";

declare module "@tanstack/react-router" {
  interface HistoryState {
    daLista?: boolean;
  }
}

const INFORMACOES = [
  { valor: "plano", rotulo: "Plano de contas" },
  { valor: "forma", rotulo: "Pagamento" },
  { valor: "competencia", rotulo: "Competência" },
  { valor: "compensacao", rotulo: "Compensação" },
  { valor: "nfe", rotulo: "NF-e" },
  { valor: "loja", rotulo: "Loja" },
];

export default function LancamentosCelular({ tipo }: { tipo: Tipo }) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const nav = useNavigate();
  const base = ROTA[tipo] as "/financeiro/contas-a-pagar";
  const pagar = tipo === "pagar";
  const rotulo = pagar ? "pagamento" : "recebimento";

  useGerarContasFixas(tipo);
  const st = useEstadoListaLancamentos(tipo);
  const busca = useDebouncedValor(st.q, 250);
  const padraoColunas = useMemo(() => COLUNAS_LANC(tipo).filter((c) => !c.papel && !c.desligada).map((c) => c.id), [tipo]);
  const [colunasMarcadas, setColunasMarcadas] = usePrefLocal<string[]>(`fin-${tipo}-colunas`, padraoColunas, ehListaTexto);
  const verColuna = (id: string) => colunasMarcadas.includes(id);

  const plano = useFinPlano();
  const centros = useCentros();
  const formas = useFinFormas();
  const contas = useFinContas();
  const situacoes = useFinSituacoes();
  const camposExtras = useCamposExtras("lancamento", !!st.filtro.campo);
  // erro-silencioso: sem o status da IA o atalho some e a tela segue igual
  const statusIA = useRascunhoIA();

  const params = useMemo(() => montarFiltrosApi(st.filtro, st.status, st.periodo, st.doc), [st.filtro, st.status, st.periodo, st.doc]);
  const lista = useListaPaginada(
    [tipo, "lista", "cel", busca, params],
    (page, per_page) => api.call(api.client.GET(base, { params: { query: { ...params, q: busca || undefined, page, per_page } } })),
    { porPagina: 30 },
  );
  const itens = lista.data?.items ?? [];
  const resumo = lista.data?.resumo;
  const semRede = !lista.data && (lista.isPaused || (lista.isError && ehErroDeRede(lista.error)));

  const recarregar = () => {
    qc.invalidateQueries({ queryKey: [tipo] });
    qc.invalidateQueries({ queryKey: ["fin-contas"] });
  };

  const [modoSelecao, setModoSelecao] = useState(st.sel.length > 0);
  const selecaoAtiva = modoSelecao || st.sel.length > 0;
  const sairSelecao = () => {
    setModoSelecao(false);
    st.setSel([]);
  };
  const acoes = useAcoesLancamentosLista(tipo, recarregar, sairSelecao, true);

  const [folha, setFolha] = useState<"" | "mais" | "filtros" | "informacoes" | "lote" | "ia">("");
  const fechar = () => setFolha("");

  const podeCriar = can(`financeiro.${tipo}.criar`);
  const podeBaixar = can("financeiro.baixar");
  const podeAjustar = can(`financeiro.${tipo}.editar`);
  const podeEnviarBoleto = !pagar && can("financeiro.boletos.editar") && can("financeiro.receber.ver");
  const podeExcluir = can(`financeiro.${tipo}.excluir`);
  const podeSelecionar = (podeBaixar || podeAjustar || podeEnviarBoleto || podeExcluir) && itens.length > 0;
  const podeIA = can("ia.usar") && !!statusIA.data?.disponivel;

  const marcarId = (id: string) => {
    st.setSel((atual) => (atual.includes(id) ? atual.filter((x) => x !== id) : [...atual, id]));
  };
  const entrarSelecao = (id?: string) => {
    setModoSelecao(true);
    if (id) st.setSel((atual) => (atual.includes(id) ? atual : [...atual, id]));
  };
  const alternarTodos = () => {
    const todosIds = itens.map((x) => x.id);
    const todosMarcados = todosIds.length > 0 && todosIds.every((id) => st.sel.includes(id));
    st.setSel(todosMarcados ? [] : todosIds);
  };

  const ativos = contarFiltrosAtivos(st.filtro, st.doc);
  const comFiltro = !!(busca || st.status || ativos > 0);
  const limparTudo = () => {
    st.setQ("");
    st.setStatus("");
    st.setFiltro(BUSCA_VAZIA(tipo));
    st.setDoc(null);
  };

  const novo = () => void nav({ to: `${ROTA[tipo]}/novo` });
  const rotuloNovo = pagar ? "Nova conta a pagar" : "Nova conta a receber";

  const vazio = comFiltro ? (
    <Empty
      icon={<MagnifyingGlass className="ic" />}
      title="Nada encontrado"
      text="Altere os filtros ou o período para ver outros lançamentos."
      action={
        <button type="button" className="btn ghost" onClick={limparTudo}>
          Limpar filtros
        </button>
      }
    />
  ) : (
    <VazioPeriodo
      periodo={st.periodo}
      ultimoEm={lista.data?.ultimo_em}
      oque={rotulo}
      artigo="o"
      onVer={st.setPeriodo}
      icon={<Wallet className="ic" />}
      acao={
        podeCriar ? (
          <Link to={`${ROTA[tipo]}/novo`} className="btn primary" data-testid="novo-lancamento">
            <Plus className="ic" />
            {rotuloNovo}
          </Link>
        ) : undefined
      }
    />
  );

  const pilulas = [
    { valor: "", rotulo: "Todas", quantidade: resumo?.total.quantidade },
    { valor: "atrasado", rotulo: "Vencidas", quantidade: resumo?.vencidos.quantidade },
    { valor: "vencem_hoje", rotulo: "Vencem hoje", quantidade: resumo?.vencem_hoje.quantidade },
    { valor: "a_vencer", rotulo: "A vencer", quantidade: resumo?.a_vencer.quantidade },
    { valor: "confirmado", rotulo: pagar ? "Pagas" : "Recebidas", quantidade: resumo?.pagos.quantidade },
    ...(st.status === "em_aberto" ? [{ valor: "em_aberto", rotulo: "Em aberto" }] : []),
    ...(st.status === "parcial" ? [{ valor: "parcial", rotulo: "Parcial" }] : []),
    ...(st.status === "cancelado" ? [{ valor: "cancelado", rotulo: "Canceladas" }] : []),
  ];

  const ajustarEmMassa = () => {
    if (st.sel.length === 0) {
      toast("Marque na lista os lançamentos a ajustar.");
      return;
    }
    st.setAjuste(true);
  };

  const acoesMais: AcaoDaFolha[] = [
    ...(podeCriar ? [{ rotulo: rotuloNovo, icone: Plus, aoTocar: novo }] : []),
    ...(podeIA ? [{ rotulo: "Adicionar com IA", icone: Sparkle, aoTocar: () => setFolha("ia") }] : []),
    ...(podeSelecionar ? [{ rotulo: "Selecionar", icone: ListChecks, aoTocar: () => entrarSelecao() }] : []),
    ...(pagar ? [{ rotulo: "Contas fixas", icone: Repeat, aoTocar: () => void nav({ to: "/financeiro/contas-fixas" }) }] : []),
    { rotulo: "Transferir entre contas", icone: ArrowsLeftRight, aoTocar: () => void nav({ to: "/financeiro/transferencia" }) },
    { rotulo: "Importar extrato", icone: FileArrowUp, aoTocar: () => void nav({ to: "/financeiro/conciliacao", search: { importar: "1" } as never }) },
    ...(podeCriar ? [{ rotulo: "Importar planilha", icone: FileArrowUp, aoTocar: () => void nav({ to: `${ROTA[tipo]}/importar` as "/financeiro/contas-a-pagar/importar" }) }] : []),
    ...(podeAjustar ? [{ rotulo: "Ajustar em massa", icone: PencilSimple, aoTocar: ajustarEmMassa }] : []),
    { rotulo: "Informações da lista", icone: SlidersHorizontal, aoTocar: () => setFolha("informacoes") },
  ];

  const contasSel = () => itens.filter((c) => st.sel.includes(c.id)).map((c) => ({ id: c.id, numero: c.numero }));
  const n = st.sel.length;
  const somaMarcados = somar(
    itens.filter((r) => st.sel.includes(r.id)),
    (r) => r.valor,
  );
  const rotuloTodos = lista.data && itens.length < lista.data.total ? `Selecionar ${itens.length} de ${lista.data.total}` : "Selecionar todas";

  // ação principal da barra de seleção: Pagar/Receber (promessa devolvida!) > Ajustar > Enviar boleto > Excluir
  const acoesLoteTodas: { id: string; rotulo: string; icone: typeof CheckCircle; ocupado?: string; perigo?: boolean; aoTocar: () => void | Promise<unknown> }[] = [
    ...(podeBaixar ? [{ id: "baixar", rotulo: pagar ? "Pagar" : "Receber", icone: CheckCircle, ocupado: "Registrando…", aoTocar: () => acoes.baixarLote(st.sel) }] : []),
    ...(podeAjustar ? [{ id: "ajustar", rotulo: "Ajustar em massa", icone: PencilSimple, aoTocar: () => void st.setAjuste(true) }] : []),
    ...(podeEnviarBoleto ? [{ id: "boleto", rotulo: "Enviar boleto", icone: Envelope, aoTocar: () => void st.setBoletoEnvio(contasSel()) }] : []),
    ...(podeExcluir ? [{ id: "excluir", rotulo: "Excluir", icone: Trash, perigo: true, ocupado: "Excluindo…", aoTocar: () => acoes.excluir(st.sel) }] : []),
  ];
  const [principalLote, ...restoLote] = acoesLoteTodas;
  const folhasLote: AcaoDaFolha[] = restoLote.map((a) => ({ rotulo: a.rotulo, icone: a.icone, perigo: a.perigo, aoTocar: () => void a.aoTocar() }));

  const infosLigadas = INFORMACOES.map((i) => i.valor).filter((v) => verColuna(v));
  const mudarInfos = (novas: string[]) => {
    const idsInfos = new Set(INFORMACOES.map((i) => i.valor));
    let proximo = colunasMarcadas.filter((id) => !idsInfos.has(id));
    for (const id of novas) proximo = alternarNaLista(proximo, id, true);
    setColunasMarcadas(proximo);
  };

  const linha = (l: Lanc) => {
    const parcialAberto = l.status === "parcial" || (l.status === "atrasado" && parseNum(l.valor_pago) > 0);
    const rotuloStatus = STATUS[l.status]?.rotulo ?? l.status;
    return (
      <Linha
        testid="linha-lancamento"
        titulo={l.entidade_nome || l.descricao}
        secundaria={<DetalhesLanc l={l} verColuna={verColuna} parcialAberto={parcialAberto} />}
        valor={brl(l.valor)}
        situacao={{ texto: rotuloStatus, tom: STATUS_TOM[l.status] ?? "neutro" }}
        href={`${ROTA[tipo]}/${l.id}`}
        aoTocar={() => void nav({ to: `${ROTA[tipo]}/$id`, params: { id: l.id }, state: { daLista: true } })}
        selecao={selecaoAtiva ? { marcada: st.sel.includes(l.id), alternar: () => marcarId(l.id) } : undefined}
        aoSegurar={podeSelecionar ? () => entrarSelecao(l.id) : undefined}
      />
    );
  };

  return (
    <div className="fin-cel">
      <Tela
        nome={`fin-${tipo}`}
        testid="lista-celular"
        topo={
          selecaoAtiva ? (
            <TopoSelecao
              titulo={`${n} ${plural(n, "selecionada", "selecionadas")}`}
              aoFechar={sairSelecao}
              aoSelecionarTodos={alternarTodos}
              rotuloTodos={rotuloTodos}
            />
          ) : (
            <Topo
              titulo={TITULO[tipo]}
              subtitulo={st.periodo.rotulo}
              aoTocarSubtitulo={() => setFolha("filtros")}
              acoes={[
                podeCriar ? { rotulo: rotuloNovo, icone: Plus, aoTocar: novo } : undefined,
                { rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setFolha("mais") },
              ]}
            />
          )
        }
        rodape={
          selecaoAtiva && principalLote ? (
            <RodapeTarefa
              resumo={{ rotulo: `${n} ${plural(n, "conta", "contas")}`, valor: brl(somaMarcados) }}
              acao={{
                id: principalLote.id,
                rotulo: principalLote.rotulo,
                icone: principalLote.icone,
                aoTocar: principalLote.aoTocar,
                carregando: acoes.baixandoLote || acoes.excluindo,
                rotuloCarregando: principalLote.ocupado,
                falta: n ? undefined : { texto: "Selecione uma conta", ir: () => undefined },
                testid: principalLote.id === "baixar" ? "baixar-lote" : undefined,
              }}
            >
              {folhasLote.length > 0 && (
                <button
                  type="button"
                  className="cel-topo-bt"
                  aria-label="Mais ações"
                  aria-haspopup="dialog"
                  data-testid="lote-acoes"
                  onClick={() => setFolha("lote")}
                >
                  <DotsThreeVertical aria-hidden="true" weight="bold" />
                </button>
              )}
            </RodapeTarefa>
          ) : undefined
        }
      >
        {!semRede && !selecaoAtiva && (
          <BuscaCelular
            rotulo={pagar ? "Fornecedor, descrição, nº ou NF-e" : "Cliente, descrição, nº ou NF-e"}
            testid="busca-lancamento"
            valor={st.q}
            aoMudar={st.setQ}
            aoFiltrar={() => setFolha("filtros")}
            filtrosAtivos={ativos + (st.status ? 1 : 0)}
          />
        )}

        <div className="fin-cel-pilulas" hidden={semRede || selecaoAtiva}>
          <Pilulas
            rotulo="Situação das contas"
            opcoes={pilulas}
            valor={st.status}
            aoEscolher={(v) => st.setStatus(v === st.status ? "" : v)}
          />
        </div>

        {!semRede && !selecaoAtiva && st.doc && (
          <div className="fin-cel-chips">
            <button
              type="button"
              className="chip on"
              data-testid="filtro-origem"
              onClick={() => {
                st.setDoc(null);
                st.setPeriodo(periodoDoMes());
              }}
            >
              <X className="ic" aria-hidden="true" />
              Só as contas{" "}
              {{ venda: "da venda", compra: "da compra", devolucao: "da devolução", devolucao_compra: "da devolução ao fornecedor" }[st.doc.origem] ?? "do documento"}
            </button>
          </div>
        )}

        {!semRede && !selecaoAtiva && can("ia.usar") && statusIA.data && !statusIA.data.disponivel && (
          <span className="fin-cel-ia-dica" data-testid="adicionar-ia-dica" title={statusIA.data.dica}>
            <Sparkle className="ic" aria-hidden="true" /> IA desativada
          </span>
        )}

        {semRede ? (
          <>
            <SemConexao detalhe={`A lista de ${TITULO[tipo].toLowerCase()} aparece quando a conexão voltar.`} />
            <Button type="button" className="cel-bt alto" onClick={() => void lista.refetch()}>
              Tentar novamente
            </Button>
          </>
        ) : (
          <>
            <ErroApoio
              consultas={[
                [plano, OQUE.plano],
                [situacoes, OQUE.situacoes],
                [contas, OQUE.contas],
                [centros, OQUE.centros],
                [formas, OQUE.formas],
                [camposExtras, "os campos personalizados"],
              ]}
            />
            {!selecaoAtiva && lista.data && itens.length > 0 && (
              <TotalDaLista
                rotulo={`Total de ${lista.data.total} ${plural(lista.data.total, "conta", "contas")}`}
                valor={brl(lista.data.soma)}
              />
            )}
            <ListaCelular
              consulta={lista}
              oque="os lançamentos"
              rotulo={TITULO[tipo]}
              itens={itens}
              chave={(r) => r.id}
              linha={linha}
              marca={(r) => `${selecaoAtiva}:${st.sel.includes(r.id)}:${infosLigadas.join(",")}`}
              grupos={porData(
                (r: Lanc) => r.vencimento.slice(0, 10),
                (r) => r.valor,
              )}
              paginacao={lista}
              vazio={vazio}
            />
          </>
        )}

        <FolhaDeAcoes aberta={folha === "mais"} onFechar={() => setFolha((x) => (x === "mais" ? "" : x))} acoes={acoesMais} />
        <FolhaDeAcoes aberta={folha === "lote"} onFechar={() => setFolha((x) => (x === "lote" ? "" : x))} acoes={folhasLote} />
        <Folha aberta={folha === "informacoes"} titulo="Informações da lista" onFechar={fechar}>
          <div className="fin-cel-grupo">
            <span className="fin-cel-rotulo">Também mostrar em cada linha</span>
            <Pilulas multipla rotulo="Informações da lista" opcoes={INFORMACOES} valor={infosLigadas} aoEscolher={mudarInfos} />
          </div>
        </Folha>

        {folha === "filtros" && (
          <FiltroLancamentosCelular
            tipo={tipo}
            periodo={st.periodo}
            status={st.status}
            filtro={st.filtro}
            doc={st.doc}
            q={st.q}
            onFechar={fechar}
            aoAplicar={({ periodo, status, filtro, doc }) => {
              st.setPeriodo(periodo);
              st.setStatus(status);
              st.setFiltro(filtro);
              st.setDoc(doc);
              fechar();
            }}
          />
        )}

        {folha === "ia" && (
          <AdicionarIAModal
            tipo={tipo}
            onClose={fechar}
            onPronto={(r) => {
              fechar();
              guardarRascunho(tipo, r);
              void nav({ to: `${ROTA[tipo]}/novo` });
            }}
          />
        )}
        {st.ajuste && <AjusteMassaModal tipo={tipo} ids={st.sel} onClose={() => st.setAjuste(false)} onDone={() => (sairSelecao(), recarregar())} />}
        {st.dup && (
          <DuplicarModal
            tipo={tipo}
            lanc={st.dup}
            onClose={() => st.setDup(null)}
            onDone={(novoLanc) => {
              st.setDup(null);
              recarregar();
              void nav({ to: `${ROTA[tipo]}/$id/editar`, params: { id: novoLanc.id } });
            }}
          />
        )}
        {st.baixar && <BaixaFolha tipo={tipo} lanc={st.baixar} onClose={() => st.setBaixar(null)} onDone={() => (st.setBaixar(null), recarregar())} />}
        {st.boletoEnvio && <EnviarBoletoModal contas={st.boletoEnvio} onClose={() => st.setBoletoEnvio(null)} />}
        {st.pix && (
          <PixModal
            lancamento={st.pix}
            onClose={() => st.setPix(null)}
            onBaixar={podeBaixar ? () => (st.setBaixar(st.pix), st.setPix(null)) : undefined}
          />
        )}
        {acoes.node}
        {acoes.gerenteLote}
      </Tela>
    </div>
  );
}

/** Segunda linha do lançamento no celular: nº, descrição (quando o título já é a pessoa), parcela, colunas ligadas e saldo restante. */
function DetalhesLanc({ l, verColuna, parcialAberto }: { l: Lanc; verColuna: (id: string) => boolean; parcialAberto: boolean }) {
  const origemTxt =
    l.origem === "conta_fixa"
      ? "Conta fixa"
      : l.origem === "venda"
        ? "Venda"
        : l.origem === "compra"
          ? "Compra"
          : l.origem === "transferencia"
            ? "Transferência"
            : "";
  const linhaPrincipal = [
    `Conta nº ${l.numero}`,
    l.entidade_nome ? l.descricao : "",
    l.parcelas > 1 ? `parcela ${l.parcela} de ${l.parcelas}` : "",
    origemTxt,
  ]
    .filter(Boolean)
    .join(" · ");

  return (
    <>
      <span className="fin-cel-l">{linhaPrincipal}</span>
      {l.entidade_fantasia && l.entidade_fantasia !== l.entidade_nome && <span className="fin-cel-l">{l.entidade_fantasia}</span>}
      {verColuna("plano") && l.plano_conta_nome && <span className="fin-cel-l">{l.plano_conta_codigo} {l.plano_conta_nome}</span>}
      {verColuna("forma") && l.forma_nome && <span className="fin-cel-l">Pagamento: {l.forma_nome}</span>}
      {verColuna("competencia") && l.competencia && <span className="fin-cel-l">Competência {dataBRd(l.competencia)}</span>}
      {verColuna("compensacao") && l.data_baixa && <span className="fin-cel-l">Compensação {dataBRd(l.data_baixa)}</span>}
      {verColuna("nfe") && l.nfe && <span className="fin-cel-l">NF-e {l.nfe}</span>}
      {verColuna("loja") && l.loja_nome && <span className="fin-cel-l">Loja: {l.loja_nome}</span>}
      {parcialAberto && <span className="fin-cel-l-saldo">Restam {brl(l.saldo)} em aberto</span>}
    </>
  );
}
