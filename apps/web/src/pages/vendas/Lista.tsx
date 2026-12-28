import { usePrefLocal } from "../../lib/prefs-local";
import { ValorCampoExtra } from "../cadastros/FiltroCampoExtra";
import { RodapePaginacao } from "../../ui/Paginacao";
import { msgErro, msgErroSimples } from "../../lib/erro";
import { acaoDoConflito } from "../../lib/versao-edicao";
import { OQUE } from "../../lib/nomes-apoio";
import { imprimirDocumento } from "../../lib/documentos";
import { abrirWhatsApp, linkWhatsApp } from "../../lib/whatsapp";
import { CarregarMais, TabelaResponsiva, type ColunaResponsiva, col5Cel } from "../../ui/ListaCartoes";
import { useListaPaginada } from "../../lib/useListaPaginada";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { ArrowsClockwise, ArrowsDownUp, Columns, Copy, CreditCard, DotsThreeVertical, DownloadSimple, Envelope, Export, Eye, FileXls, Funnel, Gift, LinkSimple, PencilSimple, Plus, Printer, Receipt, Rows, ShoppingCart, Signature, Trash, WhatsappLogo, Wrench, X } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useCallback, useState } from "react";
import { useModoUI } from "../../shell/modo-ui";
import { useVisaoPedidos } from "./quadro-visao";
import { lerTodasAsPaginas, salvarCsv } from "../../lib/csv";
import { fmtDiaISO } from "../../lib/datas";
import { doEndereco, periodoDoEndereco } from "../../lib/filtro-endereco";
import { avisoPopupBloqueado, brl, contagemSelecionados, digits, iniciaisAttrs, plural } from "../../lib/format";
import { api, useCan, useMe, usePodeImprimir } from "../../lib/session";
import { Brl, Field, Modal, Popover, Select, Spinner, useConfirm, useToast, type ToastAcao, ThAcoes } from "../../ui/ui";
import { gatilhoMais } from "../../ui/GatilhoMais";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroOpcoes } from "../../ui/ErroCarregar";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { LinkLinha } from "../../ui/LinkLinha";
import { useCopiar } from "../../ui/useCopiar";
import { useAvisarFalha } from "../../ui/useAvisarFalha";
import { useExportarCsv } from "../../ui/useExportarCsv";
import { BuscaItem } from "../estoque/comum";
import { BuscaSelect } from "../itens/comum";
import { lerLoteGuardado } from "./loteGuardado";
import { AtividadeCel, BotaoPrevia, COLUNAS_HOJE, COLUNAS_NOVAS, EntregaCel, MargemCel, NOVAS, novaDaEtapa, NotaCel, NumeroComPrevia, OrigemCel, PagamentoCel, PreviaRapida, SeletorColunas, temValidade, ValidadeCel, vazio, type AlvoPrevia, type ColNova } from "./ListaColunas";
import { dataBRd, ETAPA, periodoDoMes, PeriodoPicker, SituacaoSelo, useCanais, useMotivosPerda, useSituacoesPedido, VazioPeriodo, VendasTabs, useConfigVendas, type Etapa, type Periodo } from "./comum";
import { buscarClientesCadastro, useCentros, RECENTES_CLIENTE } from "../../lib/listas-apoio";
import { CampoEscolhido } from "../../ui/CampoEscolhido";
import { useDebouncedValor } from "../../lib/debounce";
import { useAtalhosLista } from "../../lib/atalhos";
import { useReiniciarAoTrocar } from "../../lib/useReiniciarAoTrocar";
import { virgula } from "../../lib/numeros";
import { useEmitirNotaDaVenda, useVerNoFinanceiroDaVenda } from "./acoesDaVenda";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";
import { Destaque } from "../../ui/Sugestao";

type Resumo = Schemas["PedidoResumo"];
type LoteAssinaturas = Schemas["AssinaturaLoteResultado"];
const Quadro = lazy(() => import("./Quadro"));
// UX-04: o menu de visões salvas só é baixado com a lista aberta (o bundle inicial tem teto).
const VisoesMenu = lazy(() => import("../../ui/VisoesMenu"));
const FILTROS_VAZIOS = { numero: "", entrega_de: "", entrega_ate: "", centro_custo_id: "", canal_id: "", tipo: "", campo_extra: "", valor_extra: "", vencidos: "", motivo_perda_id: "", aguardando: "", loja_id: "" };
// A janela do lote de notas só é baixada quando alguém a usa (o bundle inicial tem teto).
const LoteNotasModal = lazy(() => import("./LoteNotas").then((m) => ({ default: m.LoteNotasModal })));
const COLUNAS = { ...COLUNAS_HOJE, ...Object.fromEntries(NOVAS.map((c) => [c, COLUNAS_NOVAS[c].l])) } as Record<keyof typeof COLUNAS_HOJE | ColNova, string>;
type Col = keyof typeof COLUNAS;
/** Ordem das colunas na tabela: as de hoje, como sempre, e as novas depois. */
const ORDEM: Col[] = ["numero", "nfe", "cliente", "data", "entrega", "situacao", "vendedor", "loja", "valor", ...NOVAS];
const PADRAO: Col[] = ["numero", "nfe", "cliente", "data", "situacao", "valor"];

export function PedidosLista({ etapa }: { etapa: Etapa }) {
  const [copiarComAviso] = useCopiar();
  const E = ETAPA[etapa];
  const can = useCan();
  const podeImp = usePodeImprimir()(etapa === "venda" ? "vendas.vendas" : "vendas.orcamentos");
  // erro-silencioso: só o botão «Cupom de presente»; sem a configuração ele não aparece
  const presente = !!useConfigVendas().data?.cupom_presente && etapa === "venda";
  const podeEnviar = can(`${E.perm}.editar`); // SEG-45: enviar ao cliente exige editar (o service confere o mesmo)
  const qc = useQueryClient();
  const toast = useToast();
  const nav = useNavigate();
  const { confirm, node } = useConfirm();
  const me = useMe();
  const emitirNota = useEmitirNotaDaVenda();
  const verNoFinanceiro = useVerNoFinanceiroDaVenda();
  const situacoes = useSituacoesPedido(etapa);
  const canais = useCanais();
  const [visao, setVisao] = useVisaoPedidos(etapa);
  const modoUI = useModoUI();
  const celular = modoUI === "celular";
  const motivos = useMotivosPerda();
  const centros = useCentros({ retry: false });
  const extras = useQuery({ queryKey: ["campos-extras", etapa], queryFn: () => api.call(api.client.GET("/campos-extras", { params: { query: { entidade: etapa } } })), staleTime: 60_000 });
  // CEL-03: o Início do celular chega com ?de=&ate= (as vendas de hoje)
  // CEL-03: o Início do celular chega com ?de=&ate= e, se for o caso, &loja=; a visão padrão não passa por cima do pedido
  const [periodoPedido] = useState(() => periodoDoEndereco());
  const [periodo, setPeriodo] = useState<Periodo>(() => periodoPedido ?? periodoDoMes());
  const [q, setQ] = useState("");
  const busca = useDebouncedValor(q, 250);
  const [sit, setSit] = useState("");
  const [avancada, setAvancada] = useState(false);
  const [f, setF] = useState(() => ({ ...FILTROS_VAZIOS, loja_id: doEndereco("loja") }));
  const [cliente, setCliente] = useState<{ id: string; nome: string } | null>(null);
  const [item, setItem] = useState<{ id: string; nome: string } | null>(null);
  const [sel, setSel] = useState<string[]>([]);
  const [assinaturas, setAssinaturas] = useState<LoteAssinaturas | null>(null);
  const [lote, setLote] = useState<{ modelo: 55 | 65; ids: string[]; id: string | null } | null>(null);
  const [loteGuardado, setLoteGuardado] = useState<string | null>(lerLoteGuardado);
  const chaveCols = `colunas-${etapa}`;
  // colunas pessoais (guardadas no aparelho); as de uma visão salva ficam à parte e não as sobrescrevem
  const [colsPessoais, setColsPessoais] = usePrefLocal<Col[]>(chaveCols, PADRAO, (v): v is Col[] => Array.isArray(v));
  const [colsVisao, setColsVisao] = useState<Col[] | null>(null);
  const cols = colsVisao ?? colsPessoais;
  const setCols = (v: Col[]) => (colsVisao ? setColsVisao(v) : setColsPessoais(v));
  const podeCusto = can("relatorios.custos.ver");
  const [previa, setPrevia] = useState<AlvoPrevia | null>(null);
  const fecharPrevia = useCallback(() => setPrevia(null), []);
  useReiniciarAoTrocar(etapa, () => setPrevia(null));
  // «N» abre o novo; com uma janela aberta por cima, não (DUP-120, PENDENCIAS)
  useAtalhosLista({ novo: can(`${E.perm}.criar`) ? () => nav({ to: `${E.rota}/novo` }) : undefined });
  const query = {
    q: busca || undefined,
    situacao_id: sit || undefined,
    de: periodo.de || undefined,
    ate: periodo.ate || undefined,
    numero: Number(f.numero) || undefined,
    entrega_de: f.entrega_de || undefined,
    entrega_ate: f.entrega_ate || undefined,
    centro_custo_id: f.centro_custo_id || undefined,
    canal_id: f.canal_id || undefined,
    tipo: (f.tipo || undefined) as "produto" | undefined,
    campo_extra: f.campo_extra || undefined,
    valor_extra: f.valor_extra || undefined,
    vencidos: f.vencidos === "sim" ? true : undefined,
    aguardando_assinatura: f.aguardando === "sim" ? true : undefined,
    loja_id: f.loja_id || undefined,
    motivo_perda_id: f.motivo_perda_id || undefined,
    cliente_id: cliente?.id,
    item_id: item?.id,
  };
  const mostrar = (c: Col) => cols.includes(c) && (c !== "nfe" || etapa === "venda") && !(c in COLUNAS_NOVAS && (!novaDaEtapa(c as ColNova, etapa) || (c === "margem" && !podeCusto)));
  // Só a coluna ligada vira consulta extra na API (a lista de hoje não paga pelas novas; a validade já vem no resumo).
  // O quadro e a planilha não usam essas colunas, então não as pedem.
  const extra = (["nfe", "pagamento", "separacao", "origem", "itens", "margem", "atividade"] as Col[]).filter(mostrar).join(",");
  const consulta = { ...query, colunas: (visao === "lista" && extra) || undefined };
  const lista = useListaPaginada([E.api, consulta], (page, per_page) => api.call(api.client.GET(E.api as "/vendas", { params: { query: { ...consulta, page, per_page } } })));
  const itens = lista.data?.items ?? [];
  const c5 = (id: Col, base = "") => col5Cel(1 + ORDEM.filter(mostrar).indexOf(id), base); // 5ª célula da linha (UI-08)
  const temNovas = NOVAS.some(mostrar);
  // tablet: o que não vira coluna desce para uma linha sob «Nº»; com as colunas novas ou a nota preenchida é coisa demais
  // para aquela coluna estreita (e em fonte mono), então a linha vai para a do cliente
  const secNoCliente = temNovas || (mostrar("nfe") && itens.some((r) => r.notas?.length));
  const abrirPrevia = (r: Resumo) => setPrevia({ id: r.id, numero: r.numero, el: null, teclado: false });
  // visões salvas: filtros (todos em texto), colunas e período; sem visão escolhida nada muda
  const captarVisao = () => ({
    filtros: Object.fromEntries(
      Object.entries({
        ...f, q, situacao_id: sit, de: periodo.de, ate: periodo.ate, periodo_rotulo: periodo.rotulo,
        cliente_id: cliente?.id ?? "", item_id: item?.id ?? "",
      }).filter(([, v]) => v),
    ),
    colunas: cols,
  });
  const aplicarVisao = (v: { filtros: Record<string, string>; colunas: string[] } | null) => {
    const g = v?.filtros ?? {};
    setQ(g.q ?? "");
    setSit(g.situacao_id ?? "");
    setPeriodo(g.de || g.ate ? { de: g.de ?? "", ate: g.ate ?? "", rotulo: g.periodo_rotulo ?? "" } : periodoDoMes());
    setF({ ...FILTROS_VAZIOS, ...Object.fromEntries(Object.keys(FILTROS_VAZIOS).map((k) => [k, g[k] ?? ""])) });
    // a visão guarda só os ids; o nome vem da consulta de quem abre (com a permissão dela) e, sem acesso, fica o aviso
    setCliente(g.cliente_id ? { id: g.cliente_id, nome: "Cliente indisponível" } : null);
    setItem(g.item_id ? { id: g.item_id, nome: "Item indisponível" } : null);
    if (g.cliente_id) {
      const id = g.cliente_id;
      api.call(api.client.GET("/clientes/{id}", { params: { path: { id } } })).then((c) => setCliente((x) => (x?.id === id ? { id, nome: c.nome } : x)), () => {});
    }
    if (g.item_id) {
      const id = g.item_id;
      // a consulta da linha de venda responde produto, variação e serviço (a ficha do produto não abre variação)
      api.call(api.client.GET("/vendas/item/{id}", { params: { path: { id } } })).then((i) => setItem((x) => (x?.id === id ? { id, nome: i.nome } : x)), () => {});
    }
    const validas = (v?.colunas ?? []).filter((c): c is Col => c in COLUNAS);
    setColsVisao(validas.length ? validas : null);
  };
  const invalidar = () => {
    qc.invalidateQueries({ queryKey: ["/orcamentos"] }); // chave-dinamica: [E.api, query] em vendas/Lista.tsx (E.api = /vendas ou /orcamentos)
    qc.invalidateQueries({ queryKey: ["/vendas"] }); // chave-dinamica: [E.api, query] em vendas/Lista.tsx (E.api = /vendas ou /orcamentos)
  };

  const excluir = async (ids: string[]) => {
    const msg = etapa === "venda" ? "O estoque baixado é devolvido. Venda originada de orçamento volta a ser apenas o orçamento." : "Esta ação não pode ser desfeita.";
    if (!(await confirm(`Excluir ${ids.length === 1 ? `${E.artigo} ${E.nome}` : `${ids.length} ${E.plural.toLowerCase()}`}?`, msg, "Excluir", true))) return;
    try {
      const r = await api.call(api.client.POST(`${E.api}/excluir` as "/vendas/excluir", { body: { ids } }));
      toast(`${r.afetados} ${plural(r.afetados, "excluído", "excluídos")}`);
      setSel([]);
      invalidar();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  };
  const trocar = async (r: Resumo, situacao_id: string, acao?: (p: Schemas["Pedido"]) => ToastAcao | undefined): Promise<Schemas["Pedido"] | null> => {
    try {
      const p = await api.call(api.client.PUT(`${E.api}/{id}/situacao` as "/vendas/{id}/situacao", { params: { path: { id: r.id } }, body: { situacao_id, versao: r.atualizado_em } }));
      toast(`Situação: ${p.situacao.nome}${p.estoque_lancado ? " · estoque baixado" : ""}`, undefined, acao?.(p));
      if (p.aviso_fiscal) toast(p.aviso_fiscal, "erro");
      invalidar();
      if (etapa === "orcamento" && p.situacao.sugere_venda_id && p.etapa === "orcamento") {
        if (await confirm("Gerar a venda agora?", `A situação ${p.situacao.nome} sugere gerar a venda deste orçamento.`, "Gerar venda")) await gerarVenda(r.id);
      }
      return p;
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível alterar a situação."), "erro", acaoDoConflito(e, invalidar));
      return null;
    }
  };
  const gerarVenda = async (id: string, importado = false) => {
    if (importado && !(await confirm("Gerar a venda de um orçamento importado?", "O orçamento foi importado de planilha e é apenas histórico: a venda gerada também não baixa estoque nem lança contas a receber.", "Gerar venda"))) return;
    try {
      const v = await api.call(api.client.POST("/orcamentos/{id}/gerar-venda", { params: { path: { id } }, body: {} }));
      toast(`Venda nº ${v.numero_venda} gerada${v.estoque_lancado ? " · estoque baixado" : ""}`);
      if (v.aviso_fiscal) toast(v.aviso_fiscal, "erro");
      invalidar();
      nav({ to: "/vendas/$id", params: { id: v.id } });
    } catch (e) {
      const bloqueio = e instanceof ApiError ? e.fields.cliente_bloqueado : undefined; // CAD-04: cliente bloqueado
      toast(bloqueio ? `${bloqueio} Abra o orçamento e use «Gerar venda» para liberar com o gerente.` : msgErro(e, "Não foi possível gerar a venda."), "erro");
    }
  };
  const copiar = async (id: string) => {
    try {
      const p = await api.call(api.client.POST(`${E.api}/{id}/copia` as "/vendas/{id}/copia", { params: { path: { id } } }));
      toast(`Cópia criada: nº ${etapa === "venda" ? p.numero_venda : p.numero_orcamento}`);
      if (p.aviso_preco_hoje) toast(p.aviso_preco_hoje);
      invalidar();
      nav({ to: `${E.rota}/$id/editar`, params: { id: p.id } });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível copiar."), "erro");
    }
  };
  const enviar = async (ids: string[]) => {
    try {
      const r = await api.call(api.client.POST(`${E.api}/enviar` as "/vendas/enviar", { body: { ids } }));
      if (r.sem_email) toast("O e-mail ainda não está configurado no servidor.", "erro");
      else toast(`${r.enviados} ${plural(r.enviados, "e-mail enviado", "e-mails enviados")}${r.falhas.length ? ` · ${r.falhas.join("; ")}` : ""}`, r.falhas.length ? "erro" : undefined);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível enviar."), "erro");
    }
  };
  const avisarFalha = useAvisarFalha(); // ROB-86: a falha da API dessas duas ações do menu ganha aviso
  const whatsapp = avisarFalha(async (r: Resumo) => {
    const p = await api.call(api.client.GET(`${E.api}/{id}` as "/vendas/{id}", { params: { path: { id: r.id } } }));
    const env = await api.call(api.client.POST(`${E.api}/enviar` as "/vendas/enviar", { body: { ids: [r.id], canal: "whatsapp" } }));
    abrirWhatsApp(linkWhatsApp(p.cliente_telefone, env.texto), avisoPopupBloqueado(toast));
  }, "Não foi possível enviar por WhatsApp.");
  const copiarLink = avisarFalha(async (r: Resumo) => {
    const p = await api.call(api.client.GET(`${E.api}/{id}` as "/vendas/{id}", { params: { path: { id: r.id } } }));
    if (!p.link) return toast("Este link foi cancelado ou expirou. Abra o documento para gerar um novo.", "erro");
    await copiarComAviso(p.link, { ok: etapa === "venda" ? "Link de cobrança copiado" : "Link da proposta copiado", falha: "Não foi possível copiar o link. Selecione o texto e copie com Ctrl+C." });
  }, "Não foi possível copiar o link.");
  const agrupar = async () => {
    try {
      const p = await api.call(api.client.POST(`${E.api}/agrupar` as "/vendas/agrupar", { body: { ids: sel } }));
      toast(`Agrupados no nº ${etapa === "venda" ? p.numero_venda : p.numero_orcamento}`);
      setSel([]);
      invalidar();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível agrupar."), "erro");
    }
  };
  const { exportar, exportando } = useExportarCsv(async () => {
    const itens = await lerTodasAsPaginas((page, per_page) => api.call(api.client.GET(E.api as "/vendas", { params: { query: { ...query, page, per_page } } })), { avisar: toast });
    const linhas = [["Número", "Cliente", "Fantasia", "Data", "Entrega", "Situação", "Valor", "Vendedor", "Loja"], ...itens.map((x) => [x.numero, x.cliente_nome, x.cliente_fantasia, dataBRd(x.data), fmtDiaISO(x.prazo_entrega), x.situacao.nome, virgula(x.total), x.vendedor_nome, x.loja_nome])];
    salvarCsv(linhas, `${E.plural.toLowerCase()}.csv`);
  }, "Não foi possível exportar a planilha.");
  const imprimir = (ids: string[]) => imprimirDocumento(`/imprimir/${etapa}?ids=${ids.join(",")}`, undefined, avisoPopupBloqueado(toast));
  // ASS-01: o link de assinatura vai aos clientes dos documentos que exigem e ainda esperam o aceite; os demais voltam com o motivo.
  const gerarAssinaturas = async (ids: string[]) => {
    try {
      const r = await api.call(api.client.POST(`${E.api}/enviar-assinatura` as "/vendas/enviar-assinatura", { body: { ids } }));
      if (r.sem_email) toast("O e-mail ainda não está configurado no servidor.", "erro");
      else if (r.ignorados.length || r.falhas.length) setAssinaturas(r);
      else toast(`${r.enviados} link(s) de assinatura enviado(s)`);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível enviar as assinaturas."), "erro");
    }
  };
  const gerarNFSe = async () => {
    if (!can("fiscal.nfse.criar")) return toast("Você não tem permissão para criar notas de serviço.", "erro");
    if (sel.length !== 1) return toast("Selecione uma venda para gerar a NFS-e.", "erro");
    try {
      const n = await api.call(api.client.POST("/fiscal/nfse/de-venda", { body: { pedido_id: sel[0] } }));
      toast(`Rascunho da NFS-e nº ${n.numero} criado`);
      nav({ to: "/fiscal/nfse/$id", params: { id: n.id } });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível gerar a NFS-e."), "erro");
    }
  };
  const gerarNFCe = async () => {
    if (!can("fiscal.notas.criar")) return toast("Você não tem permissão para criar notas fiscais.", "erro");
    if (sel.length > 1) return setLote({ modelo: 65, ids: sel, id: null });
    if (sel.length !== 1) return toast("Selecione uma venda para gerar a NFC-e.", "erro");
    try {
      const n = await api.call(api.client.POST("/fiscal/nfce/de-venda", { body: { pedido_id: sel[0] } }));
      toast(`Rascunho da NFC-e nº ${n.numero} criado`);
      nav({ to: "/fiscal/nfce/$id/editar", params: { id: n.id } });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível gerar a NFC-e."), "erro");
    }
  };
  const gerarNFe = async () => {
    if (!can("fiscal.notas.criar")) return toast("Você não tem permissão para criar notas fiscais.", "erro");
    if (sel.length > 1) return setLote({ modelo: 55, ids: sel, id: null });
    if (sel.length !== 1) return toast("Selecione uma venda para gerar a NF-e.", "erro");
    try {
      const n = await api.call(api.client.POST("/fiscal/nfe/de-venda", { body: { pedido_id: sel[0] } }));
      toast(`Rascunho da NF-e nº ${n.numero} criado`);
      nav({ to: "/fiscal/nfe/$id/editar", params: { id: n.id } });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível gerar a NF-e."), "erro");
    }
  };

  const filtrosAtivos = Object.values(f).filter(Boolean).length + (cliente ? 1 : 0) + (item ? 1 : 0);
  const novoBtn = can(`${E.perm}.criar`) && (
    <Link to={`${E.rota}/novo`} className="btn primary" data-testid={`novo-${etapa}`}>
      <Plus className="ic" />
      {etapa === "venda" ? "Nova venda" : "Novo orçamento"} <span className="kbd">N</span>
    </Link>
  );

  const menuLote = (close: () => void) => (
    <>
      {sel.length === 0 && <div className="it muted" style={{ cursor: "default" }}>Selecione na lista para ações em lote</div>}
      {etapa === "venda" && loteGuardado && can("fiscal.notas.ver") && (
        <button className="it" onClick={() => (close(), setLote({ modelo: 55, ids: [], id: loteGuardado }))} data-testid="ver-lote-notas">
          <Receipt className="ic" />
          Ver o lote de notas
        </button>
      )}
      {sel.length > 0 && (
        <>
          {podeEnviar && (
            <button className="it" onClick={() => (close(), enviar(sel))}>
              <Envelope className="ic" />
              Enviar e-mails
            </button>
          )}
          {podeImp && (
            <button className="it" onClick={() => (close(), imprimir(sel))}>
              <Printer className="ic" />
              Imprimir
            </button>
          )}
          {sel.length > 1 && can(`${E.perm}.criar`) && (
            <button className="it" onClick={() => (close(), agrupar())}>
              <Rows className="ic" />
              Agrupar
            </button>
          )}
          {etapa === "venda" && (
            <>
              <button className="it" onClick={() => (close(), gerarNFe())}>
                <Receipt className="ic" />
                Gerar NF-e
              </button>
              <button className="it" onClick={() => (close(), gerarNFCe())} data-testid="gerar-nfce">
                <Receipt className="ic" />
                Gerar NFC-e
              </button>
              <button className="it" onClick={() => (close(), gerarNFSe())} data-testid="gerar-nfse">
                <Wrench className="ic" />
                Gerar NFS-e
              </button>
            </>
          )}
          {podeEnviar && (
            <button className="it" onClick={() => (close(), gerarAssinaturas(sel))} data-testid="gerar-assinaturas">
              <Signature className="ic" />
              Gerar e-Assinaturas
            </button>
          )}
        </>
      )}
      <div className="sep" />
      {can(`${E.perm}.exportar`) && (
        <button className="it" onClick={() => (close(), void exportar())} aria-disabled={exportando || undefined}>
          <Export className="ic" />
          {exportando ? "Exportando…" : "Exportar planilha"}
        </button>
      )}
      {sel.length > 0 && can(`${E.perm}.excluir`) && (
        <button className="it" style={{ color: "var(--danger)" }} onClick={() => (close(), excluir(sel))}>
          <Trash className="ic" />
          Excluir {contagemSelecionados(sel.length)}
        </button>
      )}
    </>
  );

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Vendas</div>
          <h1>{E.plural}</h1>
        </div>
        <div className="actions">
          {can(`${E.perm}.importar`) && (
            <Link to={`${E.rota}/importar`} className="btn ghost" data-testid="importar-pedidos">
              <FileXls className="ic" />
              Importar planilha
            </Link>
          )}
          <Popover
            align="right"
            trigger={gatilhoMais({ contagem: sel.length })}
          >
            {menuLote}
          </Popover>
          <SeletorColunas etapa={etapa} cols={cols} setCols={(c) => setCols(c as Col[])} padrao={PADRAO} podeCusto={podeCusto} />
          <PeriodoPicker valor={periodo} onChange={setPeriodo} proximo />
          {novoBtn}
          {etapa === "venda" && can("vendas.vendas.criar") && (
            <Link to="/vendas/novo-servico" className="btn">
              <Wrench className="ic" />
              Venda de serviço
            </Link>
          )}
        </div>
      </div>
      <VendasTabs />
      {(lista.data?.situacoes.length ?? 0) > 0 && !(visao === "quadro" && celular) && (
        <div className="sit-resumo reveal" role="group" aria-label="Resumo por situação">
          {(lista.data?.situacoes ?? []).map((s) => (
            <button key={s.situacao_id} aria-pressed={sit === s.situacao_id} onClick={() => setSit(sit === s.situacao_id ? "" : s.situacao_id)}>
              <span className={`sit-${s.cor}`} style={{ background: "none" }}>
                <i className="sit-dot" />
                {s.nome}
              </span>
              <b className="num"><Brl v={s.total} /></b>
              <small>{s.quantidade} {s.quantidade === 1 ? E.nome : E.plural.toLowerCase()}</small>
            </button>
          ))}
        </div>
      )}
      <div className="toolbar reveal">
        <CampoBusca
          valor={q} aoMudar={setQ} rotulo={`Buscar ${E.nome}`} placeholder="Cliente, CPF/CNPJ ou número"
          sugestoes={{
            buscar: async (t, signal) => (await api.call(api.client.GET(E.api as "/vendas", { params: { query: { ...query, q: t, page: 1, per_page: MAX_SUGESTOES } }, signal }))).items ?? [],
            linha: (r) => ({
              titulo: `${etapa === "venda" ? "Venda" : "Orçamento"} nº ${r.numero} · ${r.cliente_nome}`,
              detalhe: [dataBRd(r.data), r.situacao.nome, r.cliente_fantasia !== r.cliente_nome && r.cliente_fantasia].filter(Boolean).join(" · "),
              colunas: [{ titulo: "Total", valor: brl(r.total) }],
            }),
            abrir: (r) => nav({ to: `${E.rota}/$id`, params: { id: r.id } }),
          }}
        />
        <Select value={sit} onChange={(e) => setSit(e.target.value)} placeholder="Todas as situações" options={(situacoes.data ?? []).map((s) => ({ value: s.id, label: s.nome + (s.exibir_listagem ? "" : " (oculta)") }))} aria-label="Situação" style={{ width: 200 }} />
        <button className={`chip ${filtrosAtivos ? "on" : ""}`} onClick={() => setAvancada(!avancada)} aria-expanded={avancada}>
          <Funnel className="ic" />
          Busca avançada{filtrosAtivos > 0 && `: ${filtrosAtivos}`}
        </button>
        <Suspense fallback={null}>
          <VisoesMenu key={etapa} tela={etapa === "venda" ? "vendas" : "orcamentos"} captar={captarVisao} aplicar={aplicarVisao} semPadrao={!!periodoPedido} />
        </Suspense>
        <div className="seg visao" role="group" aria-label="Visão">
          <button aria-label="Lista" aria-pressed={visao === "lista"} onClick={() => setVisao("lista")} data-testid="visao-lista">
            <Rows className="ic" />
            <span className="lb2">Lista</span>
          </button>
          <button aria-label="Quadro" aria-pressed={visao === "quadro"} onClick={() => setVisao("quadro")} data-testid="visao-quadro">
            <Columns className="ic" />
            <span className="lb2">Quadro</span>
          </button>
        </div>
      </div>
      {/* UX-48: situações, canais, motivos de perda e centros de custo alimentam os filtros: uma faixa só para o conjunto (os motivos só no orçamento) */}
      <ErroApoio consultas={[[situacoes, OQUE.situacoes], [canais, OQUE.canais], ...(etapa === "orcamento" ? [[motivos, OQUE.motivosPerda] as const] : []), [centros, OQUE.centros]]} />
      {avancada && (
        <section className="fsec reveal" style={{ marginBottom: 14 }}>
          <div className="fgrid g4">
            <Field label="Código">
              <input className="num" value={f.numero} onChange={(e) => setF({ ...f, numero: digits(e.target.value) })} aria-label="Código" />
            </Field>
            <Field label="Entrega de">
              <input type="date" value={f.entrega_de} onChange={(e) => setF({ ...f, entrega_de: e.target.value })} aria-label="Entrega de" />
            </Field>
            <Field label="Entrega até">
              <input type="date" value={f.entrega_ate} onChange={(e) => setF({ ...f, entrega_ate: e.target.value })} aria-label="Entrega até" />
            </Field>
            {(me.data?.lojas.length ?? 0) > 1 && (
              <Field label="Loja">
                <Select value={f.loja_id} onChange={(e) => (setF({ ...f, loja_id: e.target.value }), setSel([]))} options={[{ value: "", label: me.data?.loja_atual?.nome ?? "Loja atual" }, ...(me.data?.lojas ?? []).filter((l) => l.id !== me.data?.loja_atual?.id).map((l) => ({ value: l.id, label: l.nome }))]} aria-label="Loja" data-testid="filtro-loja" />
              </Field>
            )}
            {etapa === "orcamento" && (
              <>
                <Field label="Validade">
                  <Select value={f.vencidos} onChange={(e) => setF({ ...f, vencidos: e.target.value })} placeholder="Todos" options={[{ value: "sim", label: "Só vencidos" }]} aria-label="Validade do orçamento" />
                </Field>
                <Field label="Motivo da perda">
                  <Select value={f.motivo_perda_id} onChange={(e) => setF({ ...f, motivo_perda_id: e.target.value })} placeholder="Todos" options={(motivos.data ?? []).map((m) => ({ value: m.id, label: m.nome }))} aria-label="Motivo da perda" />
                </Field>
              </>
            )}
            <Field label="Assinatura">
              <Select value={f.aguardando} onChange={(e) => setF({ ...f, aguardando: e.target.value })} placeholder="Todas" options={[{ value: "sim", label: "Aguardando assinatura" }]} aria-label="Assinatura do documento" />
            </Field>
            <Field label="Canal de venda">
              <Select value={f.canal_id} onChange={(e) => setF({ ...f, canal_id: e.target.value })} placeholder="Todos" options={(canais.data ?? []).map((c) => ({ value: c.id, label: c.nome }))} aria-label="Canal" />
            </Field>
            <Field como="div" label="Cliente" span={2}>
              {cliente ? (
                <CampoEscolhido nome={cliente.nome} campo="Cliente do filtro" rotulo="Limpar cliente" onLimpar={() => setCliente(null)} />
              ) : (
                <BuscaSelect label="Cliente" placeholder="Digite para buscar" buscar={buscarClientesCadastro} recentes={RECENTES_CLIENTE} render={(p, q) => <Destaque texto={p.nome} q={q} />} onPick={(p) => setCliente({ id: p.id, nome: p.nome })} />
              )}
            </Field>
            <Field como="div" label="Produto ou serviço" span={2}>
              {item ? (
                <CampoEscolhido nome={item.nome} campo="Item do filtro" rotulo="Limpar item" onLimpar={() => setItem(null)} />
              ) : (
                <div className="addrow" style={{ margin: 0 }}>
                  <BuscaItem placeholder="Produto ou serviço" onPick={(s) => setItem({ id: s.id, nome: s.nome })} />
                </div>
              )}
            </Field>
            {(centros.data ?? []).length > 0 && (
              <Field label="Centro de custo">
                <Select value={f.centro_custo_id} onChange={(e) => setF({ ...f, centro_custo_id: e.target.value })} placeholder="Todos" options={(centros.data ?? []).map((c) => ({ value: c.id, label: c.nome }))} aria-label="Centro de custo" />
              </Field>
            )}
            {etapa === "venda" && (
              <Field label="Tipo">
                <Select value={f.tipo} onChange={(e) => setF({ ...f, tipo: e.target.value })} placeholder="Produtos e serviços" options={[{ value: "produto", label: "Vendas de produtos" }, { value: "servico", label: "Vendas de serviços" }]} aria-label="Tipo" />
              </Field>
            )}
            {(extras.data ?? []).length > 0 && (
              <>
                <Field label="Campo extra">
                  <Select value={f.campo_extra} onChange={(e) => setF({ ...f, campo_extra: e.target.value, valor_extra: "" })} placeholder="Selecione" options={(extras.data ?? []).map((c) => ({ value: c.id, label: c.nome }))} aria-label="Campo extra" />
                </Field>
                <Field label="Valor do campo">
                  <ValorCampoExtra campo={(extras.data ?? []).find((c) => c.id === f.campo_extra) ?? { tipo: "texto", opcoes: [] }} valor={f.valor_extra} onChange={(valor_extra) => setF({ ...f, valor_extra })} rotulo="Valor do campo extra" />
                </Field>
              </>
            )}
          </div>
          <ErroOpcoes q={extras} oque="os campos extras" />
          <div style={{ display: "flex", justifyContent: "flex-end", marginTop: 10 }}>
            <button
              className="btn ghost"
              onClick={() => {
                setF(FILTROS_VAZIOS);
                setCliente(null);
                setItem(null);
              }}
            >
              <X className="ic" />
              Limpar filtros
            </button>
          </div>
        </section>
      )}
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque={`${E.artigo}s ${E.plural.toLowerCase()}`}
        vazio={itens.length === 0 ? <VazioPeriodo periodo={periodo} ultimoEm={lista.data?.ultimo_em} oque={E.nome} artigo={E.artigo} onVer={setPeriodo} icon={etapa === "venda" ? <ShoppingCart className="ic" /> : <Receipt className="ic" />} acao={novoBtn} /> : null}
      >
        {visao === "quadro" ? (
          <>
            <Suspense fallback={<Spinner />}>
              <Quadro etapa={etapa} itens={itens} total={lista.data?.total ?? itens.length} situacoes={situacoes.data ?? []} sitFiltro={sit} trocar={trocar} podeEditar={can(`${E.perm}.editar`)} />
            </Suspense>
            {/* o Quadro já avisa «Mostrando N de TOTAL» (quadro-nota); o aviso do CarregarMais repetiria */}
            <CarregarMais lista={lista} avisarCorte={false} />
          </>
        ) : (
          <>
            <TabelaResponsiva rotulo={E.plural} className={`table-wrap reveal${temNovas ? " com-novas" : ""}`} aoSegurar={celular ? (chave) => { const r = itens.find((x) => chave.endsWith(x.id)); if (r) abrirPrevia(r); } : undefined} paginada total={lista.data?.total} reiniciar={JSON.stringify(query)} lote={{ quantidade: sel.length, limpar: () => setSel([]), acoes: (
              <Popover
                align="right"
                trigger={gatilhoMais({ rotulo: "Ações", testid: "lote-acoes", classe: "btn" })}
              >
                {menuLote}
              </Popover>
            ) }} colunas={[{ id: "selecao", label: "Seleção", prioridade: 1, papel: "selecao" }, ...ORDEM.filter(mostrar).map(id => ({ id, label: COLUNAS[id], prioridade: (id in COLUNAS_NOVAS ? 3 : ["numero", "cliente", "situacao", "valor"].includes(id) ? 1 : id === "data" || !PADRAO.includes(id) ? 2 : 3) as 1 | 2 | 3, semCartao: id in COLUNAS_NOVAS, principal: secNoCliente && id === "cliente" })), { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" }] satisfies ColunaResponsiva[]}>
              <table>
                <thead>
                  <tr>
                    <th style={{ width: 36 }}>
                      <input type="checkbox" aria-label="Selecionar todos" checked={sel.length === itens.length} onChange={(e) => setSel(e.target.checked ? itens.map((c) => c.id) : [])} />
                    </th>
                    {mostrar("numero") && <th className={c5("numero")}>Nº</th>}
                    {mostrar("nfe") && <th className={c5("nfe")}>NF-e</th>}
                    {mostrar("cliente") && <th className={c5("cliente")}>Cliente</th>}
                    {mostrar("data") && <th className={c5("data")}>Data</th>}
                    {mostrar("entrega") && <th className={c5("entrega")}>Entrega</th>}
                    {mostrar("situacao") && <th className={c5("situacao")}>Situação</th>}
                    {mostrar("vendedor") && <th className={c5("vendedor")}>Vendedor</th>}
                    {mostrar("loja") && <th className={c5("loja")}>Loja</th>}
                    {mostrar("valor") && <th className={c5("valor", "r")}>Valor</th>}
                    {NOVAS.filter(mostrar).map((c) => (
                      <th key={c} className={c5(c, `nova${c === "itens" || c === "margem" ? " r" : ""}`)}>
                        {COLUNAS[c]}
                      </th>
                    ))}
                    <ThAcoes />
                  </tr>
                </thead>
                <tbody>
                  {itens.map((r, k) => (
                    <tr key={r.id} style={{ ["--i" as string]: k }} className={sel.includes(r.id) ? "sel" : ""} {...linhaClicavel(() => nav({ to: `${E.rota}/$id`, params: { id: r.id } }), { href: `${E.rota}/${r.id}` })} data-testid={`linha-${etapa}`}>
                      <td>
                        <input type="checkbox" aria-label={`Selecionar nº ${r.numero}`} checked={sel.includes(r.id)} onChange={(e) => setSel(e.target.checked ? [...sel, r.id] : sel.filter((x) => x !== r.id))} />
                      </td>
                      {mostrar("numero") && (
                        <td className={c5("numero", "mono")}>
                          {celular ? (
                            <>
                              <LinkLinha href={`${E.rota}/${r.id}`}>{r.numero}</LinkLinha>
                              <BotaoPrevia numero={r.numero} aoAbrir={() => abrirPrevia(r)} />
                            </>
                          ) : (
                            <>
                              <NumeroComPrevia id={r.id} numero={r.numero} href={`${E.rota}/${r.id}`} aoAbrir={setPrevia} />
                              {modoUI === "tablet" && <BotaoPrevia numero={r.numero} aoAbrir={() => abrirPrevia(r)} />}
                            </>
                          )}
                          {r.importado && <span className="pill-t" data-testid="selo-importado" title="Importado de planilha: histórico, sem estoque nem financeiro">importado</span>}
                          {etapa === "orcamento" && r.etapa === "venda" && <span className="conv">→ venda {r.numero_venda}</span>}
                        </td>
                      )}
                      {mostrar("nfe") && <td className={c5("nfe")}>{r.notas?.length ? <NotaCel notas={r.notas} podeVer={can("fiscal.notas.ver")} /> : vazio}</td>}
                      {mostrar("cliente") && (
                        <td className={c5("cliente")}>
                          <div className="cell-name" {...iniciaisAttrs(r.cliente_nome || "Consumidor")}>
                            <b>{r.cliente_nome || "Consumidor"}</b>
                            {r.cliente_fantasia && r.cliente_fantasia !== r.cliente_nome && <small>{r.cliente_fantasia}</small>}
                          </div>
                        </td>
                      )}
                      {mostrar("data") && <td className={c5("data")}>{dataBRd(r.data)}</td>}
                      {mostrar("entrega") && <td className={c5("entrega")}>{r.prazo_entrega ? dataBRd(r.prazo_entrega) : <span className="muted">—</span>}</td>}
                      {mostrar("situacao") && (
                        <td className={c5("situacao")}>
                          <SituacaoSelo s={r.situacao} />
                          {r.assinatura_pendente && <span className="pill-t" data-testid="selo-assinatura">Aguardando assinatura</span>}
                          {etapa === "orcamento" && r.vencido && <span className="pill-t vencido" data-testid="selo-vencido">Vencido</span>}
                          {r.tipo === "servico" && etapa === "venda" && <span className="pill-t">serviço</span>}
                        </td>
                      )}
                      {mostrar("vendedor") && <td className={c5("vendedor")}>{r.vendedor_nome || <span className="muted">—</span>}</td>}
                      {mostrar("loja") && <td className={c5("loja")}>{r.loja_nome}</td>}
                      {mostrar("valor") && <td className={c5("valor", "r num")}>{brl(r.total)}</td>}
                      {mostrar("pagamento") && <td className={c5("pagamento", "c2")}>{r.pagamento ? <PagamentoCel p={r.pagamento} /> : vazio}</td>}
                      {mostrar("separacao") && <td className={c5("separacao", "c2")}>{r.entrega ? <EntregaCel e={r.entrega} /> : vazio}</td>}
                      {mostrar("validade") && <td className={c5("validade", "c2")}>{temValidade(r) ? <ValidadeCel r={r} /> : vazio}</td>}
                      {mostrar("origem") && <td className={c5("origem", "c2")}>{r.canal_nome ? <OrigemCel nome={r.canal_nome} canal={r.canal_origem} /> : vazio}</td>}
                      {mostrar("itens") && <td className={c5("itens", "r num")}>{r.itens_qtd ?? vazio}</td>}
                      {mostrar("margem") && <td className={c5("margem", "r num")}>{r.margem_pct ? <MargemCel pct={r.margem_pct} /> : vazio}</td>}
                      {mostrar("atividade") && <td className={c5("atividade", "c2")}>{r.atividade ? <AtividadeCel a={r.atividade} /> : vazio}</td>}
                      <td>
                        <div className="row-act">
                          {can(`${E.perm}.editar`) && r.situacao.permite_edicao && !(etapa === "orcamento" && r.etapa === "venda") && (
                            <Link to={`${E.rota}/$id/editar`} params={{ id: r.id }} className="icon-btn" aria-label={`Editar nº ${r.numero}`}>
                              <PencilSimple className="ic" />
                            </Link>
                          )}
                          <Popover
                            align="right"
                            className="pop"
                            trigger={({ toggle, ref, open }) => (
                              <button ref={ref} className="icon-btn" onClick={toggle} aria-expanded={open} aria-label={`Ações do nº ${r.numero}`}>
                                <DotsThreeVertical className="ic" />
                              </button>
                            )}
                          >
                            {(close) => (
                              <>
                                <Link to={`${E.rota}/$id`} params={{ id: r.id }} className="it" onClick={close}>
                                  <Eye className="ic" />
                                  {etapa === "orcamento" ? "Ver proposta" : "Ver venda"}
                                </Link>
                                {can(`${E.perm}.editar`) && !(etapa === "orcamento" && r.etapa === "venda") && (
                                  <div className="it" style={{ cursor: "default", display: "block" }}>
                                    <small className="muted" style={{ display: "block", marginBottom: 4 }}>
                                      <ArrowsClockwise className="ic sm" /> Alterar situação
                                    </small>
                                    <select value={r.situacao.id} onChange={(e) => (close(), trocar(r, e.target.value))} aria-label={`Situação do nº ${r.numero}`} style={{ width: "100%" }}>
                                      {(situacoes.data ?? []).map((s) => (
                                        <option key={s.id} value={s.id}>
                                          {s.nome}
                                        </option>
                                      ))}
                                    </select>
                                  </div>
                                )}
                                {etapa === "orcamento" && r.etapa === "orcamento" && can("vendas.vendas.criar") && (
                                  <button className="it" onClick={() => (close(), gerarVenda(r.id, r.importado))}>
                                    <ShoppingCart className="ic" />
                                    Gerar venda
                                  </button>
                                )}
                                {etapa === "orcamento" && r.etapa === "venda" && (
                                  <Link to="/vendas/$id" params={{ id: r.id }} className="it" onClick={close}>
                                    <ShoppingCart className="ic" />
                                    Abrir a venda nº {r.numero_venda}
                                  </Link>
                                )}
                                {can(`${E.perm}.criar`) && (
                                  <button className="it" onClick={() => (close(), copiar(r.id))}>
                                    <Copy className="ic" />
                                    Gerar cópia
                                  </button>
                                )}
                                {etapa === "venda" && can("fiscal.notas.criar") && (
                                  <button className="it" onClick={() => (close(), void emitirNota(r.id))} data-testid="emitir-nota-linha">
                                    <DownloadSimple className="ic" />
                                    Emitir nota
                                  </button>
                                )}
                                {etapa === "venda" && can("financeiro.receber.ver") && (
                                  <button className="it" onClick={() => (close(), verNoFinanceiro(r.id, r.situacao.lanca_financeiro))} data-testid="ver-no-financeiro-linha">
                                    <CreditCard className="ic" />
                                    Ver no financeiro
                                  </button>
                                )}
                                {etapa === "venda" && can("vendas.devolucoes.criar") && (
                                  <button className="it" onClick={() => (close(), nav({ to: "/vendas/devolucoes/nova", search: { venda: r.numero } as never }))} data-testid="gerar-devolucao">
                                    <ArrowsDownUp className="ic" />
                                    Gerar devolução
                                  </button>
                                )}
                                {podeImp && (
                                  <button className="it" onClick={() => (close(), imprimir([r.id]))}>
                                    <Printer className="ic" />
                                    Imprimir (A4)
                                  </button>
                                )}
                                {etapa === "venda" && podeImp && (
                                  <button className="it" onClick={() => (close(), imprimirDocumento(`/imprimir/cupom?id=${r.id}`, undefined, avisoPopupBloqueado(toast)))}>
                                    <Printer className="ic" />
                                    Imprimir cupom
                                  </button>
                                )}
                                {presente && podeImp && (
                                  <button className="it" onClick={() => (close(), imprimirDocumento(`/imprimir/cupom?id=${r.id}&presente=1`, undefined, avisoPopupBloqueado(toast)))} data-testid="cupom-presente">
                                    <Gift className="ic" />
                                    Cupom de presente
                                  </button>
                                )}
                                {podeEnviar && (
                                  <>
                                    <button className="it" onClick={() => (close(), enviar([r.id]))}>
                                      <Envelope className="ic" />
                                      Enviar por e-mail
                                    </button>
                                    <button className="it" onClick={() => (close(), whatsapp(r))}>
                                      <WhatsappLogo className="ic" />
                                      Enviar por WhatsApp
                                    </button>
                                  </>
                                )}
                                <button className="it" onClick={() => (close(), copiarLink(r))}>
                                  <LinkSimple className="ic" />
                                  {etapa === "venda" ? "Link de cobrança" : "Copiar link da proposta"}
                                </button>
                                {can(`${E.perm}.excluir`) && r.situacao.permite_edicao && !(etapa === "orcamento" && r.etapa === "venda") && (
                                  <>
                                    <div className="sep" />
                                    <button className="it" style={{ color: "var(--danger)" }} onClick={() => (close(), excluir([r.id]))}>
                                      <Trash className="ic" />
                                      Excluir
                                    </button>
                                  </>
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
            <CarregarMais lista={lista} />
            <RodapePaginacao total={lista.data?.total ?? 0} nome={E.nome} plural={E.plural.toLowerCase()} extra={<b className="num">{brl(lista.data?.soma)}</b>} botoes={false} />
          </>
        )}
      </CorpoDaLista>
      {node}
      <PreviaRapida etapa={etapa} alvo={previa} onClose={fecharPrevia} />
      <Modal
        open={!!assinaturas}
        onClose={() => setAssinaturas(null)}
        title="e-Assinaturas"
        footer={
          <button className="btn primary" onClick={() => setAssinaturas(null)}>
            Fechar
          </button>
        }
      >
        {assinaturas && (
          <div data-testid="resultado-assinaturas">
            <p>
              <b>{assinaturas.enviados}</b> link(s) de assinatura enviado(s).
            </p>
            {assinaturas.falhas.length > 0 && (
              <>
                <p className="muted">Não foi possível enviar:</p>
                <ul>
                  {assinaturas.falhas.map((m) => (
                    <li key={m}>{m}</li>
                  ))}
                </ul>
              </>
            )}
            {assinaturas.ignorados.length > 0 && (
              <>
                <p className="muted">Não receberam o link:</p>
                <ul>
                  {assinaturas.ignorados.map((i) => (
                    <li key={i.id}>
                      {i.numero ? `nº ${i.numero}` : "Documento"}
                      {i.cliente ? ` · ${i.cliente}` : ""}: {i.motivo}
                    </li>
                  ))}
                </ul>
              </>
            )}
          </div>
        )}
      </Modal>
      {lote && (
        <Suspense fallback={null}>
          <LoteNotasModal
            modelo={lote.modelo}
            ids={lote.ids}
            loteId={lote.id}
            onClose={() => (setLote(null), setSel([]), invalidar())}
            onLote={(id) => {
              setLoteGuardado(id);
              setLote((a) => (a ? { ...a, id } : a));
            }}
          />
        </Suspense>
      )}
    </>
  );
}
