import { useLinhasComId } from "../../lib/useLinhasComId";
import { msgFixa, msgErroSimples, temErrosDeCampo } from "../../lib/erro";
import { OQUE } from "../../lib/nomes-apoio";
import { unitario, quantidadeEditavel } from "../itens/comum";
import { acaoConflitoDeEdicao } from "../../lib/versao-edicao";
import { ApiError, ehProblema, type Schemas } from "@nitrous/api-client";
import { PedirAlteracao } from "../../ui/AprovacaoCaixa";
import { ArrowLeft, ArrowRight, CaretDown, Lock, PencilSimple, Plus, X } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useSaidaSegura } from "../../lib/saida-segura";
import { useIrParaErro } from "../../lib/ir-para-erro";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { brl, plural } from "../../lib/format";
import { enderecoPrincipal, telefoneDe } from "../../lib/pessoa";
import { fmtDiaISO } from "../../lib/datas";
import { api, useCan, useLojaDaTela, useMe } from "../../lib/session";
import { Empty, Field, Select, Spinner, Switch, useToast, Input, Textarea } from "../../ui/ui";
import { useAvisarFalha } from "../../ui/useAvisarFalha";
import { ErroApoio, ErroCarregar, ErroOpcoes, erroDoDetalhe } from "../../ui/ErroCarregar";
import { BuscaItem, CamposExtrasInputs } from "../estoque/comum";
import { BuscaSelect } from "../itens/comum";
import { precoDaEmbalagem, reverEmbalagens } from "../itens/embalagens";
import { ComecarDeModelo } from "./Modelos";
import { adicionarLinha, contaNoTotal, infoItem, linhaDe, LinhasTabela, qtdBase, sub, trocaEmbalagem, usePagamento, type Linha } from "./blocos";
import { lotesDoEnvio } from "./blocos-calculo";
import { lerInicial, limparInicial } from "./inicial";
import { usePromocoesPedido, type PromoLinha } from "./promocoes";
import { ETAPA, hoje, useCanais, useConfigVendas, useSituacoesPedido, type Etapa } from "./comum";
import { useModoUI } from "../../shell/modo-ui";
import { PERM_ORCAR, PERM_VENDER_DIRETO } from "../campo/documento";
import { creditoDisponivel, creditoDoCadastro, type ClienteCampo } from "../campo/cliente";
import { avisoDoMaximoDeParcelas } from "../campo/pagamento-regras";
import { EsperaModal } from "../estoque/EsperaModal";
import { CODIGOS_DE_GERENTE, ConfirmaPagamento, NOMES_PASSOS, passoDoErro, Revisao, ResumoLado, Trilha } from "./passos";
import { ativosOuAtual, buscarClientesCadastro, buscarTransportadoras, useCentros, useFormas, useFuncionarios, RECENTES_CLIENTE } from "../../lib/listas-apoio";
import { CampoEscolhido } from "../../ui/CampoEscolhido";
import { apiNum, arred, n2, parseNum } from "../../lib/numeros";
import { useAtalhoSalvar } from "../../lib/atalhos";
import { Destaque, PessoaSugerida } from "../../ui/Sugestao";
import { SelectBusca } from "../../ui/SelectBusca";

// Cadastro rápido de cliente (o mesmo passo a passo do Modo vendedor), só carregado quando alguém pede «Cadastrar cliente novo».
const CadastroRapidoCliente = lazy(() => import("../campo/CadastroRapidoCliente").then((m) => ({ default: m.CadastroRapidoCliente })));
const VendedorNovo = lazy(() => import("./VendedorNovo").then((m) => ({ default: m.VendedorNovo })));
// só quem tem crédito pré-autorizado liberado (PERM-16b) baixa o quadro
const CreditoNaVenda = lazy(() => import("./CreditoNaVenda").then((m) => ({ default: m.CreditoNaVenda })));
// ME-01: cotação de frete pelo Melhor Envio (carregada só quando alguém pede «Cotar frete»).
const CotarFrete = lazy(() => import("./CotarFrete").then((m) => ({ default: m.CotarFrete })));
const NovoNoCelular = lazy(() => import("./NovoNoCelular"));
const MOTIVOS = ["Selecione o cliente", "Adicione ao menos um produto ou serviço", "Confirme o pagamento"];

type Info = Schemas["ItemParaVendaInfo"];
type Pessoa = { id: string; nome: string };
type End = Schemas["EnderecoEntrega"];

const chaveDe = (l: Linha, cli: string | undefined, dia: string) => `${l.item_id}|${parseNum(l.quantidade) || 0}|${cli ?? ""}|${dia}|${l.tabelaManual ? l.tabela_id : ""}`;

type PedidoFormProps = { etapa: Etapa; id?: string; servico?: boolean };

/** Com um destes no endereço, o documento novo fica no formulário também no celular. */
const SO_NO_FORMULARIO = ["completo", "de", "oportunidade", "vale"];

export function PedidoForm(props: PedidoFormProps) {
  const modo = useModoUI();
  const can = useCan();
  // CEL-05: no celular, o documento novo de produtos abre o fluxo do app de campo. Decidido uma vez: girar o aparelho não troca de tela.
  const [noFluxo] = useState(() => {
    const busca = new URLSearchParams(window.location.search);
    return modo === "celular" && !props.id && !props.servico && can(props.etapa === "venda" ? PERM_VENDER_DIRETO : PERM_ORCAR) && !SO_NO_FORMULARIO.some((p) => busca.has(p));
  });
  return noFluxo ? (
    <Suspense fallback={<div className="page"><Spinner /></div>}>
      <NovoNoCelular etapa={props.etapa} />
    </Suspense>
  ) : (
    <FormularioDoPedido {...props} />
  );
}

function FormularioDoPedido({ etapa, id, servico = false }: PedidoFormProps) {
  const E = ETAPA[etapa];
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const me = useMe();
  const can = useCan();
  const situacoes = useSituacoesPedido(etapa);
  const canais = useCanais();
  const formas = useFormas();
  // REG-01: regras de venda do funcionário (o servidor impõe; aqui só o aviso antes de enviar)
  // erro-silencioso: só antecipa os avisos das regras; o servidor as impõe na gravação
  const regras = useQuery({ queryKey: ["campo", "regras"], queryFn: () => api.call(api.client.GET("/campo/regras")), staleTime: 60_000, retry: false });
  const config = useConfigVendas();
  const centros = useCentros({ retry: false });
  const funcionarios = useFuncionarios({ enabled: can("cadastros.funcionarios.ver") });
  // Prévia do próximo número; sem ela (falhou) o campo fica vazio e, sem editar, a API numera o pedido na gravação (UX-24)
  const num = useQuery({ queryKey: ["vendas-numeracao"], queryFn: () => api.call(api.client.GET("/vendas-numeracao")), retry: false });
  const existente = useQuery({ queryKey: ["pedido", id], enabled: !!id, queryFn: () => api.call(api.client.GET(`${E.api}/{id}` as "/vendas/{id}", { params: { path: { id: id! } } })) });

  // TROCA-LOJA-63: a loja do documento (a do registro; no novo, a do formulário). Preço, promoção e frete são calculados nela,
  // mesmo que outra aba tenha trocado a loja da sessão.
  const lojaForm = useLojaDaTela();
  const lojaDoc = existente.data?.loja_id ?? (lojaForm || undefined);

  const [tipo, setTipo] = useState<"produto" | "servico">(servico ? "servico" : "produto");
  const [numero, setNumero] = useState("");
  const [editNum, setEditNum] = useState(false);
  const [cliente, setCliente] = useState<Pessoa | null>(null);
  const [espera, setEspera] = useState<number | null>(null); // EST-08: linha sem saldo com «Avisar quando chegar» aberto
  const [data, setData] = useState(hoje());
  const [validade, setValidade] = useState("");
  const [validadeAte, setValidadeAte] = useState("");
  const [situacao, setSituacao] = useState("");
  const [vendedor, setVendedor] = useState("");
  const [prazo, setPrazo] = useState(hoje());
  const [aos, setAos] = useState("");
  const [campanha, setCampanha] = useState<Pessoa | null>(null);
  const [canal, setCanal] = useState("");
  const [cc, setCc] = useState("");
  const [intro, setIntro] = useState("");
  const [extras, setExtras] = useState<Record<string, unknown>>({});
  const [linhas, setLinhas] = useState<Linha[]>([]);
  const [transp, setTransp] = useState<Pessoa | null>(null);
  const [frete, setFrete] = useState("");
  const [comEnd, setComEnd] = useState(false);
  const [entregaNaNFe, setEntregaNaNFe] = useState(false); // X-39b
  const [end, setEnd] = useState<End>({});
  const [desc, setDesc] = useState("");
  const [descTipo, setDescTipo] = useState<"valor" | "percentual">("valor");
  const [exibirTotal, setExibirTotal] = useState(true);
  const [cupom, setCupom] = useState(""); // OE-22
  const [obs, setObs] = useState("");
  const [obsInt, setObsInt] = useState("");
  const [gerente, setGerente] = useState("");
  const [pedeLimite, setPedeLimite] = useState(false); // OE-06: o limite de crédito barrou a venda; o código de gerente libera
  const [erros, setErros] = useState<Record<string, string>>({});
  const [codigosErro, setCodigosErro] = useState<string[]>([]); // ROB-64: o código da regra que barrou o salvar (`problem.type`), não a frase
  const irParaErro = useIrParaErro();
  const [salvando, setSalvando] = useState(false);
  const [carregado, setCarregado] = useState(!id);
  const [versao, setVersao] = useState<string>();
  const travado = !!existente.data?.travado;
  const edicao = !!id;
  const modoUI = useModoUI();
  // passos (LX-20): um pedido salvo abre no passo 4 (revisão) com todos os passos livres; o novo começa no 1
  const [passo, setPasso] = useState(id ? 3 : 0);
  const [confTotal, setConfTotal] = useState<number | null>(null); // total em que o pagamento foi confirmado: mudar itens, frete ou desconto desfaz
  const [dadosAbertos, setDadosAbertos] = useState(etapa === "orcamento" || modoUI === "desktop");
  const [cadastrando, setCadastrando] = useState(false);
  const [novoVendedor, setNovoVendedor] = useState(false);
  const [cotando, setCotando] = useState(false);
  const [recusa, setRecusa] = useState(""); // edicao-58: recusa de alteração em venda já concretizada
  const [erroSalvar, setErroSalvar] = useState("");
  const tituloRef = useRef<HTMLHeadingElement>(null);
  const montou = useRef(false);
  // ROB-21: sujo = alguém digitou/escolheu algo (onInput da tela) ou os itens mudaram depois de carregar; padrões que chegam sozinhos não contam
  const [tocou, setTocou] = useState(false);
  const [linhasBase, setLinhasBase] = useState<string | null>(null);
  useEffect(() => { if (carregado) setLinhasBase(JSON.stringify(linhas)); }, [carregado]); // eslint-disable-line react-hooks/exhaustive-deps -- a base da saída segura são as linhas no instante em que carregou, não a cada edição
  const saida = useSaidaSegura(tocou || (linhasBase !== null && JSON.stringify(linhas) !== linhasBase));

  // padrões do documento novo
  useEffect(() => {
    const cfg = config.data; // numa constante: o estreitamento vale dentro dos `setState(x => …)`
    if (id || !cfg) return;
    if (etapa === "orcamento") {
      setIntro((x) => x || cfg.texto_introducao);
      setObs((x) => x || cfg.texto_obs_orcamento);
    } else setObs((x) => x || cfg.texto_obs_venda);
  }, [config.data, id, etapa]);
  useEffect(() => {
    if (!id && !situacao && situacoes.data) setSituacao(situacoes.data.find((s) => s.padrao)?.id ?? situacoes.data[0]?.id ?? "");
  }, [situacoes.data, situacao, id]);
  useEffect(() => {
    if (!id && !canal && canais.data) setCanal(canais.data.find((c) => c.padrao)?.id ?? "");
  }, [canais.data, canal, id]);
  useEffect(() => {
    if (!id && !vendedor && me.data?.funcionario_id) setVendedor(me.data.funcionario_id);
  }, [me.data, vendedor, id]);
  // troca: a devolução manda para cá o cliente do vale já preenchido na URL
  const [valeTroca] = useState(() => new URLSearchParams(window.location.search));
  useEffect(() => {
    const cid = valeTroca.get("cliente");
    if (!id && cid) setCliente((c) => c ?? { id: cid, nome: valeTroca.get("clienteNome") ?? "Cliente" });
  }, [id, valeTroca]);

  // edição
  useEffect(() => {
    const d = existente.data;
    if (!d || carregado) return;
    (async () => {
      setTipo(d.tipo as "produto");
      setNumero(String((etapa === "venda" ? d.numero_venda : d.numero_orcamento) ?? ""));
      setCliente(d.cliente_id ? { id: d.cliente_id, nome: d.cliente_fantasia || d.cliente_nome } : null);
      setData((etapa === "venda" ? d.data_venda : d.data_orcamento) || hoje());
      setValidade(d.validade);
      setValidadeAte(d.validade_ate);
      setSituacao(d.situacao.id);
      setVendedor(d.vendedor_id ?? "");
      setPrazo(d.prazo_entrega);
      setAos(d.aos_cuidados);
      setCampanha(d.campanha_roi_id ? { id: d.campanha_roi_id, nome: d.campanha_roi_nome || "Campanha" } : null);
      setCanal(d.canal_id ?? "");
      setCc(d.centro_custo_id ?? "");
      setIntro(d.introducao);
      setExtras(d.campos_extras);
      // ROB-60: a leitura falhou ≠ item sem dados; a linha cai no fallback de hoje e a pessoa é avisada uma vez
      let leituraFalhou = 0;
      const infos = await Promise.all(
        d.itens.map((it) =>
          infoItem(it.item_id, d.loja_id).catch(() => {
            leituraFalhou++;
            return null;
          }),
        ),
      );
      if (leituraFalhou > 0) toast(`Não foi possível ler os dados de ${leituraFalhou} ${leituraFalhou === 1 ? "item" : "itens"} desta venda (estoque e tabelas de preço). Confira as linhas antes de salvar.`, "erro");
      setLinhas(
        d.itens.map((it, i) => {
          const base = infos[i] ?? ({ id: it.item_id, tipo: it.tipo, nome: it.nome, codigo: it.codigo, unidade: it.unidade, variacao: it.variacao, variacoes: [], precos: [], estoque: "0", pai_id: it.pai_id, foto_id: it.foto_id } as unknown as Info);
          const dataDoc = (etapa === "venda" ? d.data_venda : d.data_orcamento) || hoje();
          const l = linhaDe(base, { nome: it.pai_id ? it.nome.replace(new RegExp(` - ${it.variacao}$`), "") : it.nome, detalhes: it.detalhes, quantidade: quantidadeEditavel(it.embalagem_fator ? it.embalagem_quantidade : it.quantidade), tabela_id: it.tabela_id ?? "", origem: it.preco_origem || undefined, valor_unit: unitario(it.embalagem_fator ? it.embalagem_valor : it.valor_unit), ...(it.embalagem_fator ? { embalagem: { id: it.embalagem_id ?? "", sigla: it.embalagem_sigla, fator: parseNum(it.embalagem_fator) } } : {}), desconto: parseNum(it.desconto) ? n2(it.desconto) : "", desconto_tipo: it.desconto_tipo as "valor", controla_lote: it.controla_lote, lotes: it.lotes?.filter((x) => x.escolhido).map((x) => ({ lote_id: x.lote_id, codigo: x.codigo, quantidade: x.quantidade })), ...(it.opcional ? { opcional: true, opcional_aceito: it.opcional_aceito } : {}) });
          return { ...l, auto: !l.embalagem, manual: it.preco_origem === "manual", origem: it.preco_origem && it.preco_origem !== "manual" ? it.preco_origem : undefined, chave: chaveDe(l, d.cliente_id ?? undefined, dataDoc) };
        }),
      );
      setTransp(d.transportadora_id ? { id: d.transportadora_id, nome: d.transportadora_nome } : null);
      setFrete(parseNum(d.frete) ? n2(d.frete) : "");
      if (d.endereco_entrega) (setComEnd(true), setEnd(d.endereco_entrega));
      setEntregaNaNFe(!!d.entrega_na_nfe);
      setDesc(parseNum(d.desconto) ? n2(d.desconto) : "");
      setDescTipo(d.desconto_tipo as "valor");
      setCupom(d.cupom_codigo ?? "");
      setExibirTotal(d.exibir_total);
      pag.carregar(d);
      setObs(d.observacoes);
      setObsInt(d.observacoes_internas);
      setVersao(d.atualizado_em);
      setCarregado(true);
    })();
    // eslint-disable-next-line react-hooks/exhaustive-deps -- carrega o pedido só quando os dados chegam; `pag` (gancho de pagamento, declarado abaixo) é objeto novo a cada render e repetiria a carga
  }, [existente.data, carregado, etapa]);

  const idsLinhas = useLinhasComId();
  const rowsComId = linhas.map((l, i) => ({ l, i, idLinha: idsLinhas.chave(i) }));
  const prod = rowsComId.filter((x) => x.l.tipo === "produto");
  const serv = rowsComId.filter((x) => x.l.tipo === "servico");
  // OE-22: promoção e cupom calculados pelo servidor, rateados nas linhas; o subtotal da linha já sai com eles
  const gravado = existente.data && carregado ? { pronto: true, itens: new Set(existente.data.itens.map((it) => it.item_id)), linhas: existente.data.itens.map((it): PromoLinha => ({ origem: it.promocao_origem, desconto: parseNum(it.desconto_promocao), cupom: parseNum(it.desconto_cupom) })) } : null;
  const promo = usePromocoesPedido({ linhas, data, cliente: cliente?.id, loja: lojaDoc, cupom, gravado });
  const liquida = (l: Linha, i: number) => Math.max(0, arred(sub(l) - (promo.da(i)?.desconto ?? 0) - (promo.da(i)?.cupom ?? 0)));
  const totProd = prod.reduce((s, x) => s + (contaNoTotal(x.l) ? liquida(x.l, x.i) : 0), 0);
  const totServ = serv.reduce((s, x) => s + (contaNoTotal(x.l) ? liquida(x.l, x.i) : 0), 0);
  const descValor = descTipo === "percentual" ? ((totProd + totServ) * (parseNum(desc) || 0)) / 100 : parseNum(desc) || 0;
  const total = arred(totProd + totServ - descValor + (parseNum(frete) || 0));
  const pag = usePagamento(total, formas.data, !id, { aceitaVale: true, cliente: cliente?.id, emissao: data });
  // «Ver formulário completo» do Modo vendedor: o pedido montado por passos chega preenchido (só em documento novo)
  const [doCampo] = useState(() => (!id && new URLSearchParams(window.location.search).get("de") === "campo" ? lerInicial() : null));
  useEffect(() => {
    if (!doCampo) return;
    if (doCampo.cliente) setCliente(doCampo.cliente);
    setLinhas(doCampo.linhas);
    setDesc(doCampo.desconto);
    setDescTipo(doCampo.desconto_tipo);
    if (doCampo.observacoes) setObs(doCampo.observacoes);
    if (doCampo.frete) setFrete(doCampo.frete);
    if (doCampo.cupom) setCupom(doCampo.cupom);
    if (doCampo.observacoes_internas) setObsInt(doCampo.observacoes_internas);
    pag.carregar(doCampo.pagamento);
    if (doCampo.cliente && doCampo.linhas.length > 0) setPasso(2); // cliente e itens já vêm do passo a passo do campo: falta confirmar o pagamento
    // eslint-disable-next-line react-hooks/exhaustive-deps -- carrega o pedido do campo uma vez, na montagem
  }, []);
  const sitAtual = situacoes.data?.find((s) => s.id === situacao);
  const proximo = (etapa === "venda" ? num.data?.vendas : num.data?.orcamentos) ?? 0;
  const previaNum = num.isError && num.data === undefined ? "" : String(proximo + 1);
  const chaveFicha = (cid: string) => ["clientes", "pedido", "ficha", cid, id ?? ""];
  // na edição, o pedido aberto fica fora do crédito usado, como na conferência do servidor ao salvar
  const lerFicha = (cid: string) => api.call(api.client.GET("/clientes/{id}", { params: { path: { id: cid }, query: id ? { sem_pedido: id } : {} } }));
  const ficha = useQuery({
    queryKey: chaveFicha(cliente?.id ?? ""),
    enabled: !!cliente && !cliente.id.startsWith("tmp-"),
    queryFn: () => lerFicha(cliente!.id),
    staleTime: 60_000,
    retry: false,
  });

  // ---- passos (LX-20) ----
  const pagOk = edicao || confTotal === total;
  const oks = [!!cliente, linhas.length > 0, pagOk];
  const primeiraFalta = oks.findIndex((x) => !x); // -1: tudo pronto para salvar
  const livre = (i: number) => edicao || oks.slice(0, i).every(Boolean);
  const avisarFalta = (i: number) => {
    if (i === 0) setErros((e) => ({ ...e, cliente_id: "Selecione o cliente." }));
    toast(`${MOTIVOS[i]} para prosseguir.`, "erro");
  };
  const irPara = (i: number) => {
    if (i === passo) return;
    if (!livre(i)) return avisarFalta(primeiraFalta);
    setPasso(i);
  };
  const continuar = () => {
    if (passo >= 3) return void salvar();
    if (!oks[passo]) return avisarFalta(passo);
    setPasso(passo + 1);
  };
  // Ctrl S num pedido novo, antes do passo 4: leva ao passo que falta (ou à revisão, se está tudo pronto)
  const salvarOuIrAoQueFalta = () => {
    if (edicao || passo === 3) return void salvar();
    if (primeiraFalta === -1) return setPasso(3);
    if (primeiraFalta === passo) return avisarFalta(passo);
    setPasso(primeiraFalta);
    toast(`${MOTIVOS[primeiraFalta]} para salvar.`, "erro");
  };
  useEffect(() => {
    if (!montou.current) {
      montou.current = true;
      return;
    }
    window.scrollTo({ top: 0 });
    tituloRef.current?.focus({ preventScroll: true });
  }, [passo]);

  const adicionar = async (s: { id: string; embalagem_id?: string | null }) => {
    const embId = s.embalagem_id ?? undefined; // OE-10: o código lido era o de uma embalagem (a caixa): a linha entra nela
    const somar = (fator?: number) => {
      // fator-61b: a linha salva numa caixa de outro fator fica como está; o que se lê agora entra na caixa de hoje, em linha própria
      const ja = linhas.findIndex((l) => l.item_id === s.id && l.embalagem?.id === embId && l.embalagem?.fator === fator);
      if (ja >= 0) setLinhas((ls) => ls.map((l, j) => (j === ja ? { ...l, quantidade: quantidadeEditavel(arred((parseNum(l.quantidade) || 0) + 1, 3)) } : l)));
      return ja >= 0;
    };
    if (!embId && somar()) return;
    try {
      const e = embId ? (await api.call(api.client.GET("/produtos/{id}/embalagens", { params: { path: { id: s.id } } }))).embalagens.find((x) => x.id === embId) : undefined;
      if (e && somar(parseNum(e.fator))) return;
      const info = await infoItem(s.id, lojaDoc);
      let nova = linhaDe(info, { auto: true });
      if (e) nova = { ...nova, ...trocaEmbalagem(nova, e) };
      setLinhas((ls) => [...ls, nova]);
      if (info.aviso_venda) toast(`${info.nome}: ${info.aviso_venda}`, "erro");
    } catch (e) {
      toast(msgFixa(e, "Não foi possível carregar o item."), "erro");
    }
  };
  // MOD-01: «Começar de um modelo» — o servidor devolve as linhas do modelo; cada uma entra pelo mesmo caminho do «adicionar»
  // (infoItem + linhaDe: preço da tabela de agora, saldo e aviso do item) e quem salva continua sendo o formulário.
  const aplicarModelo = async (modeloId: string) => {
    try {
      const m = await api.call(api.client.GET("/modelos-pedido/{id}/montar", { params: { path: { id: modeloId } } }));
      const novas = await Promise.all(
        m.linhas.map(async (l) => linhaDe(await infoItem(l.item_id, lojaDoc), { quantidade: quantidadeEditavel(l.quantidade), detalhes: l.detalhes, desconto: parseNum(l.desconto) ? n2(l.desconto) : "", desconto_tipo: l.desconto_tipo === "percentual" ? "percentual" : "valor" })),
      );
      setLinhas((ls) => novas.reduce((acc, n) => adicionarLinha(acc, n).linhas, ls));
      const juntar = (atual: string, novo: string) => (!novo || atual.includes(novo) ? atual : atual ? `${atual}\n${novo}` : novo);
      setObs((x) => juntar(x, m.observacoes));
      setObsInt((x) => juntar(x, m.observacoes_internas));
      m.avisos.forEach((a) => toast(a, "erro"));
      novas.forEach((l) => {
        const av = m.linhas.find((x) => x.item_id === l.item_id)?.aviso_venda;
        if (av) toast(`${l.nome}: ${av}`, "erro");
      });
      toast(`Modelo ${m.nome} aplicado`);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível aplicar o modelo."), "erro");
    }
  };
  const set = (i: number, patch: Partial<Linha>) => setLinhas((ls) => ls.map((l, j) => (j === i ? { ...l, ...patch } : l)));
  const trocarVariacao = async (i: number, itemID: string) => {
    const info = await infoItem(itemID, lojaDoc);
    const atual = linhas[i];
    const preco = info.precos.find((p) => p.tabela_id === atual.tabela_id) ?? info.precos[0];
    set(i, { item_id: info.id, variacao: info.variacao, codigo: info.codigo, estoque: info.estoque, reservado: info.reservado, precos: info.precos, valor_unit: unitario(preco?.valor ?? atual.valor_unit), embalagem: undefined });
  };
  /** ALT-01: a pessoa aceitou o substituto sugerido: a linha vira o item alternativo e mantém quantidade, tabela, desconto e detalhes. */
  const trocarItem = async (i: number, itemID: string) => {
    try {
      const info = await infoItem(itemID, lojaDoc);
      const atual = linhas[i];
      const nova = linhaDe(info, { quantidade: atual.quantidade, desconto: atual.desconto, desconto_tipo: atual.desconto_tipo, detalhes: atual.detalhes });
      const preco = info.precos.find((p) => p.tabela_id === atual.tabela_id);
      set(i, { ...nova, ...(preco ? { tabela_id: preco.tabela_id, valor_unit: unitario(preco.valor) } : {}), embalagem: undefined, lotes: undefined });
      toast(`${atual.nome} trocado por ${info.nome}.`);
      if (info.aviso_venda) toast(`${info.nome}: ${info.aviso_venda}`, "erro");
    } catch (e) {
      toast(msgFixa(e, "Não foi possível carregar o item."), "erro");
    }
  };
  const trocarTabela = (i: number, tabela: string) => {
    const l = linhas[i];
    const p = l.precos.find((x) => x.tabela_id === tabela);
    if (l.embalagem && p) return void api.call(api.client.GET("/produtos/{id}/embalagens", { params: { path: { id: l.item_id } } })).then((r) => set(i, { tabela_id: tabela, valor_unit: precoDaEmbalagem(r.embalagens.find((e) => e.id === l.embalagem!.id) ?? { preco_venda: "", fator: String(l.embalagem!.fator) }, parseNum(p.valor)) }));
    set(i, { tabela_id: tabela, auto: true, tabelaManual: true, manual: false, origem: undefined, ...(p ? { valor_unit: unitario(p.valor) } : {}) });
  };
  // OE-24: regras de preço. O preço da linha nova acompanha a quantidade, o cliente e a tabela; preço digitado, linha já gravada
  // e linha de embalagem ficam como estão. Em pedido gravado, só «Recalcular preços» refaz as linhas antigas.
  const resolver = async (l: Linha, cli: string | undefined) => {
    const q = parseNum(l.quantidade) || 0;
    if (q <= 0) return null;
    return api.call(api.client.GET("/precos/resolver", { params: { query: { item_id: l.item_id, quantidade: apiNum(l.quantidade), ...(cli ? { cliente_id: cli } : {}), ...(l.tabelaManual && l.tabela_id ? { tabela_id: l.tabela_id } : {}), ...(lojaDoc ? { loja_id: lojaDoc } : {}), ...(data ? { data } : {}) } } }));
  };
  const chavePreco = (l: Linha) => chaveDe(l, cliente?.id, data);
  const aplicarPreco = (l: Linha, r: NonNullable<Awaited<ReturnType<typeof resolver>>>, chave: string, refazer = false): Partial<Linha> => {
    if (r.regra_id) return { tabela_id: r.tabela_id ?? l.tabela_id, valor_unit: unitario(r.valor), origem: r.origem, chave };
    // sem regra: só desfaz o que uma regra tinha feito (volta ao preço da tabela); o resto não muda
    if (!l.origem && !refazer) return { chave };
    const padrao = l.tabelaManual ? l.tabela_id : ((l.precos.find((p) => p.padrao) ?? l.precos[0])?.tabela_id ?? l.tabela_id);
    return { tabela_id: padrao, valor_unit: unitario(r.valor), origem: undefined, chave };
  };
  const chaves = linhas.map((l) => (l.auto && !l.manual && !l.embalagem && l.chave !== chavePreco(l) ? chavePreco(l) : "")).join("§");
  // ROB-59: chaves de preço cuja consulta falhou; um aviso por chave e sem nova tentativa sozinha (a pessoa muda quantidade ou cliente e a chave muda)
  const precoFalhou = useRef(new Set<string>());
  useEffect(() => {
    // ROB-60: chave que já não é de nenhuma linha (a pessoa mudou produto, quantidade ou tabela) sai da lista de falhas: se voltar, consulta de novo
    const atuais = new Set(linhas.map(chavePreco));
    precoFalhou.current.forEach((k) => atuais.has(k) || precoFalhou.current.delete(k));
    if (!chaves.replaceAll("§", "")) return;
    // debounce:ok recalcula o preço das linhas pela API (resolver) com a lista atual, não é o valor de um campo
    const quando = setTimeout(() => {
      linhas.forEach((l, i) => {
        const chave = chavePreco(l);
        if (!l.auto || l.manual || l.embalagem || l.chave === chave || precoFalhou.current.has(chave)) return;
        resolver(l, cliente?.id)
          .then((r) => r && setLinhas((ls) => ls.map((x, j) => (j === i && chavePreco(x) === chave && !x.manual ? { ...x, ...aplicarPreco(x, r, chave) } : x))))
          .catch((e) => {
            precoFalhou.current.add(chave);
            toast(msgFixa(e, "Não foi possível atualizar o preço desta linha. Confira o valor antes de salvar."), "erro");
          });
      });
    }, 350);
    return () => clearTimeout(quando);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- chaves resume as linhas; recalcula só quando ela muda
  }, [chaves]);
  const recalcularPrecos = async () => {
    // ROB-60: falha da consulta (exceção) ≠ sem regra (resposta vazia); a linha que falhou mantém o preço atual
    let tentadas = 0;
    let falhas = 0;
    const novas = await Promise.all(
      linhas.map(async (l) => {
        if (l.embalagem) return l;
        tentadas++;
        const chave = chavePreco(l);
        precoFalhou.current.delete(chave); // pedido explícito da pessoa: tenta de novo mesmo se a chave falhou antes
        try {
          const r = await resolver(l, cliente?.id);
          return r ? { ...l, auto: true, manual: false, ...aplicarPreco(l, r, chavePreco(l), true) } : l;
        } catch {
          falhas++;
          precoFalhou.current.add(chave); // o aviso é o resumo abaixo; o efeito automático não repete por linha
          return l;
        }
      }),
    );
    if (falhas < tentadas) setLinhas(novas);
    if (falhas === 0) toast("Preços recalculados pelas regras da tabela. Salve para registrar.");
    else if (falhas === tentadas) toast("Não foi possível recalcular os preços. Confira o valor antes de salvar.", "erro");
    else toast(`Preços recalculados em ${tentadas - falhas} de ${tentadas} linhas. ${falhas} não ${falhas === 1 ? "pôde" : "puderam"} ser ${falhas === 1 ? "lido" : "lidos"}: confira o valor antes de salvar.`, "erro");
  };
  const avisarFalha = useAvisarFalha(); // ROB-86: o endereço do cliente que não veio avisa em vez de ficar calado
  const prefillEnd = avisarFalha(async () => {
    if (!cliente) return;
    const c = await api.call(api.client.GET("/clientes/{id}", { params: { path: { id: cliente.id } } }));
    const p = enderecoPrincipal(c.enderecos);
    if (p) setEnd({ cep: p.cep, logradouro: p.logradouro, numero: p.numero, complemento: p.complemento, bairro: p.bairro, cidade: p.cidade, uf: p.uf });
  }, "Não foi possível carregar o endereço do cliente.");

  /** O documento como vai ao servidor (ao salvar e na conferência do crédito). */
  const montarCorpo = (): Schemas["PedidoInput"] => {
    const { condicao, condicao_pagamento_id, parcelas } = pag.corpo();
    return {
      numero: editNum && parseNum(numero) ? parseNum(numero) : undefined,
      tipo,
      cliente_id: cliente?.id,
      vendedor_id: vendedor || undefined,
      situacao_id: situacao || undefined,
      campanha_roi_id: campanha?.id ?? "",
      canal_id: canal || undefined,
      centro_custo_id: cc || undefined,
      data,
      validade: etapa === "orcamento" ? validade : "",
      validade_ate: etapa === "orcamento" ? validadeAte : "",
      prazo_entrega: prazo,
      aos_cuidados: aos,
      introducao: etapa === "orcamento" ? intro : "",
      transportadora_id: transp?.id,
      frete: apiNum(frete),
      endereco_entrega: comEnd ? end : undefined,
      entrega_na_nfe: comEnd && entregaNaNFe,
      desconto: apiNum(desc),
      desconto_tipo: descTipo,
      exibir_total: exibirTotal,
      itens: linhas.map((l) => ({ item_id: l.item_id, detalhes: l.detalhes, quantidade: apiNum(l.quantidade), tabela_id: l.tabela_id || undefined, valor_unit: apiNum(l.valor_unit), desconto: apiNum(l.desconto), desconto_tipo: l.desconto_tipo, ...(l.manual ? { preco_origem: "manual" } : {}), ...(l.embalagem ? { embalagem_id: l.embalagem.id || undefined, fator: String(l.embalagem.fator) } : {}), ...(l.opcional && etapa === "orcamento" ? { opcional: true, ...(l.opcional_aceito === true ? { opcional_aceito: true } : {}) } : {}), ...lotesDoEnvio(l) })),
      condicao,
      condicao_pagamento_id,
      parcelas,
      observacoes: obs,
      observacoes_internas: obsInt,
      campos_extras: extras,
      codigo_gerente: gerente || undefined,
      ...(id || cupom.trim() ? { cupom_codigo: cupom.trim() } : {}),
    };
  };
  const salvar = async () => {
    if (!cliente) {
      setErros({ cliente_id: "Selecione o cliente." });
      setCodigosErro([]);
      setPasso(0);
      return toast("Selecione o cliente.", "erro");
    }
    if (linhas.length === 0) {
      setPasso(1);
      return toast("Adicione pelo menos um produto ou serviço.", "erro");
    }
    if (!pagOk) {
      setPasso(2);
      return toast("Confirme o pagamento para salvar.", "erro");
    }
    if (id && !versao) return;
    setSalvando(true);
    setErros({});
    setCodigosErro([]);
    setErroSalvar("");
    setRecusa("");
    const corpo = montarCorpo();
    try {
      const p = id
        ? await api.call(api.client.PUT(`${E.api}/{id}` as "/vendas/{id}", { params: { path: { id } }, body: { ...corpo, versao } }))
        : await api.call(api.client.POST(E.api as "/vendas", { body: corpo }));
      qc.invalidateQueries({ queryKey: ["/orcamentos"] }); // chave-dinamica: [E.api, query] em vendas/Lista.tsx (E.api = /vendas ou /orcamentos)
      qc.invalidateQueries({ queryKey: ["/vendas"] }); // chave-dinamica: [E.api, query] em vendas/Lista.tsx (E.api = /vendas ou /orcamentos)
      qc.invalidateQueries({ queryKey: ["pedido", p.id] });
      qc.invalidateQueries({ queryKey: ["vendas-numeracao"] });
      if (doCampo) limparInicial();
      // CRM de campo (fase 3): «Gerar pedido» numa oportunidade ganha chega aqui com ?oportunidade=; o pedido salvo fica ligado a ela
      const oportunidade = !id ? valeTroca.get("oportunidade") : null;
      if (oportunidade) {
        void api.call(api.client.POST("/crm-campo/oportunidades/{id}/pedido", { params: { path: { id: oportunidade } }, body: { pedido_id: p.id } })).then(
          () => qc.invalidateQueries({ queryKey: ["crm"] }),
          (e: unknown) => toast(msgFixa(e, "O pedido foi salvo, mas não foi possível vinculá-lo à oportunidade."), "erro"),
        );
      }
      toast(`${E.Nome} nº ${etapa === "venda" ? p.numero_venda : p.numero_orcamento} salv${E.artigo}${p.estoque_lancado ? " · estoque baixado" : ""}`);
      if (p.aviso_limite) toast(p.aviso_limite, "erro");
      if (p.aviso_abaixo_custo) toast(p.aviso_abaixo_custo, "erro");
      if (p.aviso_aprovacao) toast(p.aviso_aprovacao, "erro"); // PERM-09: o orçamento vai precisar de aprovação para virar venda
      if (p.aviso_promocao) toast(p.aviso_promocao);
      if (p.aviso_duplicado) toast(p.aviso_duplicado, "erro");
      for (const a of p.avisos_cadastro ?? []) if (a.origem === "restricao") toast(a.texto, "erro"); // CAD-04: o aviso é o do servidor, o mesmo da faixa do pedido
      if (p.aviso_fiscal) toast(p.aviso_fiscal, "erro");
      saida.liberar();
      nav({ to: `${E.rota}/$id`, params: { id: p.id } });
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(e.fields);
        reverEmbalagens(qc, e.fields);
        const codigos = e.codigo ? [e.codigo] : [];
        setCodigosErro(codigos);
        if (ehProblema(e, "limite-credito")) setPedeLimite(true);
        if (ehProblema(e, "aprovacao_necessaria_alteracao")) setRecusa(e.message);
        // volta ao passo do campo que falta (a faixa vermelha do topo diz o motivo)
        const alvo = passoDoErro(Object.keys(e.fields), codigos);
        if (alvo !== null) (setPasso(alvo), alvo === 0 && setDadosAbertos(true));
        setErroSalvar(temErrosDeCampo(e) ? (Object.values(e.fields)[0] as string) : e.message);
        toast(temErrosDeCampo(e) ? (Object.values(e.fields)[0] as string) : e.message, "erro", acaoConflitoDeEdicao(e));
        irParaErro(); // depois da troca de passo pintar
      } else toast("Não foi possível salvar agora.", "erro");
    } finally {
      setSalvando(false);
    }
  };
  useAtalhoSalvar(salvarOuIrAoQueFalta, { aoEnter: () => (edicao ? void salvar() : continuar()) });

  // carregar o pedido falhou: o erro (ou o «não encontrado» do 404) no lugar do formulário, nunca o formulário vazio nem o Spinner para sempre
  if (id && !carregado && erroDoDetalhe(existente)) return <ErroCarregar q={existente} oque={`${E.artigo} ${E.nome}`} />;
  if (id && !carregado && existente.isError) return <Empty title="Documento não encontrado" action={<Link to={E.rota} className="btn">Voltar</Link>} />;
  if (id && !carregado) return <Spinner />;
  if (cadastrando)
    return (
      <Suspense fallback={<Spinner />}>
        {saida.node}
        <CadastroRapidoCliente
          aoCadastrar={(c: ClienteCampo) => {
            setCliente({ id: c.id, nome: c.nome });
            setCadastrando(false);
            qc.invalidateQueries({ queryKey: chaveFicha(c.id) });
          }}
          aoFechar={() => setCadastrando(false)}
        />
      </Suspense>
    );

  const podeEsperar = can("vendas.orcamentos.criar|vendas.vendas.criar|estoque.ajustes.criar");
  const linhaEspera = espera !== null ? linhas[espera] : undefined;
  const tabela = (rows: typeof rowsComId, t: "produto" | "servico") => (
    <>
      <LinhasTabela rows={rows} tipo={t} travado={travado} erros={erros} promo={promo.da} set={set} remover={(i) => setLinhas(idsLinhas.remover(linhas, i))} trocarVariacao={trocarVariacao} trocarTabela={trocarTabela} trocarItem={trocarItem} opcionais={etapa === "orcamento"} esperar={podeEsperar && cliente ? setEspera : undefined} />
      {t === "produto" && linhaEspera && (
        <EsperaModal open onClose={() => setEspera(null)} item={{ id: linhaEspera.item_id, nome: linhaEspera.nome }} cliente={cliente} quantidade={linhaEspera.quantidade} pedidoId={id} />
      )}
    </>
  );
  const secItens = (t: "produto" | "servico") => {
    const rows = t === "produto" ? prod : serv;
    const titulo = t === "produto" ? "Produtos" : "Serviços";
    return (
      <section className={`fsec reveal ${travado ? "travada" : ""}`} id={`p-${t}`} key={t}>
        <header>
          <h2>{titulo}</h2>
          <p>{t === "produto" ? "Produto (ou a variação), quantidade, valor de venda e desconto por linha." : "Serviço, quantidade, valor e desconto por linha."}</p>
        </header>
        {rows.length > 0 ? tabela(rows, t) : <div className="empty" style={{ padding: 14 }}>Nenhum {t === "produto" ? "produto" : "serviço"} n{E.artigo} {E.nome}</div>}
        {!travado && (
          <div className="addrow">
            <BuscaItem tipo={t} uso="venda" placeholder={t === "produto" ? "Buscar produto por nome, código ou leitor" : "Buscar serviço"} onPick={adicionar} />
            {edicao && rows.length > 0 && (
              <button type="button" className="btn" onClick={recalcularPrecos} title="Recalcula o preço das linhas pelas regras das tabelas de preço (vigência e quantidade mínima)">
                Recalcular preços
              </button>
            )}
          </div>
        )}
        {rows.length > 0 && (
          <div className="tot-line">
            <span>
              Total de {titulo.toLowerCase()} <b className="num">{brl(t === "produto" ? totProd : totServ)}</b>
            </span>
          </div>
        )}
        {erros.itens && t === "produto" && <small className="err">{erros.itens}</small>}
      </section>
    );
  };
  const money = (label: string, v: string, s: (x: string) => void, err?: string) => (
    <Field label={label} error={err}>
      <div className="money">
        <i>R$</i>
        <Input className="num" inputMode="decimal" value={v} onChange={(e) => s(e.target.value)} onBlur={(e) => e.target.value && s(n2(e.target.value))} aria-label={label} disabled={travado} />
      </div>
    </Field>
  );
  const pedeGerente = pedeLimite || !!erros.codigo_gerente || !!erros.cliente_bloqueado || codigosErro.some((c) => CODIGOS_DE_GERENTE.includes(c));


  // ---- resumo, trilha e revisão ----
  const nomeCli = cliente?.nome ?? "";
  const pc = pag.corpo();
  const avisosRegras: string[] = [];
  const totalSalvo = existente.data ? Number(existente.data.total) : null;
  if (regras.data?.pedido_minimo && total > 0 && total < Number(regras.data.pedido_minimo) && (totalSalvo === null || total < totalSalvo)) avisosRegras.push(`Pedido abaixo do seu mínimo (${brl(Number(regras.data.pedido_minimo))}).`);
  if (regras.data?.max_parcelas && pc.parcelas.length > regras.data.max_parcelas && pc.parcelas.length > (existente.data?.parcelas.length ?? 0)) avisosRegras.push(avisoDoMaximoDeParcelas(regras.data.max_parcelas));
  const mudouPreco = linhas.some((l) => {
    const lista = l.precos.find((x) => x.tabela_id === l.tabela_id)?.valor;
    return !l.embalagem && lista != null && l.valor_unit !== "" && Math.abs(parseNum(l.valor_unit) - parseNum(lista)) > 0.00005;
  });
  if (regras.data?.preco_travado && mudouPreco) avisosRegras.push("Preço bloqueado: o valor unitário segue a tabela.");
  const formaNome = formas.data?.find((f) => f.id === pc.parcelas[0]?.forma_id)?.nome;
  const pagTexto = pc.condicao === "sem" ? "Sem parcelas" : `${pc.condicao === "avista" ? "À vista" : `${pc.parcelas.length}x`}${formaNome ? ` · ${formaNome}` : ""}`;
  const nItens = `${linhas.length} ${plural(linhas.length, "item", "itens")}`;
  const freteV = parseNum(frete) || 0;
  const lanca = sitAtual && etapa === "venda" ? (sitAtual.lanca_estoque ? (sitAtual.lanca_financeiro ? "baixa o estoque e lança o financeiro" : "baixa o estoque") : sitAtual.lanca_financeiro ? "lança o financeiro" : "não baixa estoque") : "";
  const subTrilha = [nomeCli || "Selecione o cliente", linhas.length ? `${nItens} · ${brl(totProd + totServ)}` : "Produtos e serviços", pagOk ? pagTexto : "Condição e forma", "Revisar e salvar"];
  const faltas = oks.map((ok, i) => (ok ? "" : MOTIVOS[i])).filter(Boolean);
  const numeroTxt = editNum || id ? numero : previaNum || "—";
  const resumoDados = `nº ${numeroTxt} · ${fmtDiaISO(data)}${sitAtual ? ` · ${sitAtual.nome}` : ""}${funcionarios.data?.items.find((f) => f.id === vendedor) ? ` · ${funcionarios.data.items.find((f) => f.id === vendedor)!.nome}` : ""}${canais.data?.find((c) => c.id === canal) ? ` · ${canais.data.find((c) => c.id === canal)!.nome}` : ""}`;
  const confirmaTexto = pc.condicao === "sem" ? "Sem parcelas" : pc.parcelas.length ? `${pc.parcelas.length}x de ${brl(pc.parcelas[0].valor)}${formaNome ? ` no ${formaNome}` : ""}, a 1ª em ${fmtDiaISO(pc.parcelas[0].vencimento)}` : "Sem parcelas";
  const iniciais = nomeCli.split(" ").filter(Boolean).slice(0, 2).map((x) => x[0]).join("").toUpperCase();
  const f = ficha.data;
  // o que ocupa o limite é o que o servidor confere: contas em aberto e vendas aprovadas sem financeiro
  const uso = f ? creditoDoCadastro(f) : null;
  const credito = uso ? creditoDisponivel(uso.limite ?? undefined, uso.em_uso, f?.limite_zero_vale) : null;
  const endCli = enderecoPrincipal(f?.enderecos);

  const passoCliente = (
    <div className="passo entra">
      <div className="passo-h">
        <h2 tabIndex={-1} ref={tituloRef}>
          Cliente {etapa === "orcamento" ? "do orçamento" : "da venda"}
        </h2>
        <p>Selecione o cliente. Os dados {etapa === "orcamento" ? "do orçamento" : "da venda"} são preenchidos automaticamente; abra para alterar.</p>
      </div>
      <section className="fsec reveal" id="p-cliente">
        <header>
          <h2>
            Cliente<span className="req" aria-hidden="true">*</span>
          </h2>
        </header>
        {cliente ? (
          <div className="cli-esc" role="group" aria-label="Cliente selecionado" data-testid="cliente-escolhido">
            <span className="ini" aria-hidden="true">
              {iniciais}
            </span>
            <div>
              <b>{cliente.nome}</b>
              {f?.documento_formatado && (
                <small>
                  {f.documento_formatado}
                  {endCli?.logradouro ? ` · ${endCli.logradouro}${endCli.numero ? `, ${endCli.numero}` : ""}${endCli.bairro ? ` · ${endCli.bairro}` : ""}` : ""}
                </small>
              )}
              {(f?.email || f?.celular || f?.telefone) && <small>{[f.email, telefoneDe(f)].filter(Boolean).join(" · ")}</small>}
              <ErroOpcoes q={ficha} oque="a ficha do cliente (contato e crédito)" />
            </div>
            <div className="sit">
              {credito !== null && <span className={`pill-ok ${credito < 0 ? "pill-no" : ""}`}>{credito < 0 ? `Limite de crédito excedido: ${brl(-credito)}` : `Crédito livre: ${brl(credito)}`}</span>}
              <button className="btn sm" type="button" onClick={() => setCliente(null)} aria-label="Alterar cliente">
                <X className="ic" />
                Alterar
              </button>
            </div>
          </div>
        ) : (
          <div className="busca-cli">
            <Field como="div" label="Cliente" req error={erros.cliente_id}>
              <BuscaSelect
                label="Cliente"
                placeholder="Digite o nome, o documento ou o telefone"
                buscar={buscarClientesCadastro}
                recentes={RECENTES_CLIENTE}
                render={(p, q) => <PessoaSugerida nome={p.nome} documento={p.documento_formatado} q={q} />}
                onPick={(p) => {
                  setCliente({ id: p.id, nome: p.nome });
                  setErros(({ cliente_id: _c, ...resto }) => resto);
                  // OE-05: aviso do cadastro do cliente (quem não pode ver a ficha não recebe o aviso aqui, mas o pedido o traz ao salvar)
                  qc.fetchQuery({ queryKey: chaveFicha(p.id), queryFn: () => lerFicha(p.id), staleTime: 60_000 })
                    .then((c) => (c.aviso_venda && toast(`${p.nome}: ${c.aviso_venda}`, "erro"), c.condicao_pagamento_id && pag.padraoDoCliente(c.condicao_pagamento_id)))
                    .catch((e) => toast(msgFixa(e, "Não foi possível ler o aviso do cadastro deste cliente. Abra a ficha para conferir."), "erro"));
                }}
              />
            </Field>
            {can("cadastros.clientes.criar") && (
              <button type="button" className="btn" onClick={() => setCadastrando(true)} data-testid="cliente-novo">
                Cadastrar cliente novo
              </button>
            )}
          </div>
        )}
        <details className="mais-dados" open={dadosAbertos} onToggle={(e) => setDadosAbertos((e.currentTarget as HTMLDetailsElement).open)}>
          <summary>
            <CaretDown className="ic" />
            Dados {etapa === "orcamento" ? "do orçamento" : "da venda"} <small>· {resumoDados}</small>
          </summary>
            <div className="fgrid g4">
              <Field como="div" label="Número" error={erros.numero} hint={editNum || id ? undefined : "Automático"}>
                <div className="inbtn">
                  <Input className="num" value={editNum || id ? numero : previaNum} disabled={!editNum} onChange={(e) => setNumero(e.target.value)} aria-label="Número" />
                  <button className="btn" type="button" aria-label="Editar número" onClick={() => (setEditNum(true), !numero && previaNum && setNumero(previaNum))}>
                    <PencilSimple className="ic" />
                  </button>
                </div>
              </Field>
              <Field label="Data" req error={erros.data}>
                <Input type="date" value={data} onChange={(e) => setData(e.target.value)} aria-label="Data" />
              </Field>
              {etapa === "orcamento" ? (
                <>
                  <Field label="Validade" error={erros.validade}>
                    <Input value={validade} onChange={(e) => setValidade(e.target.value)} placeholder="Ex.: 10 dias" aria-label="Validade" />
                  </Field>
                  <Field label="Válido até" error={erros.validade_ate} hint="Depois desta data o orçamento aparece como vencido">
                    <Input type="date" value={validadeAte} onChange={(e) => setValidadeAte(e.target.value)} aria-label="Válido até" />
                  </Field>
                </>
              ) : (
                <Field label="Situação" req error={erros.situacao_id}>
                  <Select value={situacao} onChange={(e) => setSituacao(e.target.value)} options={(situacoes.data ?? []).map((s) => ({ value: s.id, label: s.nome }))} aria-label="Situação" />
                  {sitAtual && (
                    <small className="lanca" data-testid="lanca">
                      Ao salvar: <b>{sitAtual.lanca_estoque ? (sitAtual.lanca_financeiro ? "baixa o estoque e lança o financeiro" : "baixa o estoque") : sitAtual.lanca_financeiro ? "lança o financeiro" : "não baixa estoque"}</b>
                    </small>
                  )}
                </Field>
              )}
              <Field como="div" label="Vendedor" error={erros.vendedor_id}>
                {funcionarios.data ? (
                  <SelectBusca value={vendedor} onChange={(e) => setVendedor(e.target.value)} placeholder="Sem vendedor" options={ativosOuAtual(funcionarios.data.items, vendedor).map((f) => ({ value: f.id, label: f.nome }))} aria-label="Vendedor" />
                ) : (
                  <input value={existente.data?.vendedor_nome ?? me.data?.nome ?? ""} readOnly aria-label="Vendedor" />
                )}
                <ErroOpcoes q={funcionarios} oque="os vendedores" />
                {funcionarios.data && can("cadastros.funcionarios.criar") && (
                  <button type="button" className="btn ghost" onClick={() => setNovoVendedor(true)} data-testid="vendedor-novo">
                    <Plus className="ic" />
                    Adicionar novo
                  </button>
                )}
              </Field>
              <Field label="Prazo de entrega" error={erros.prazo_entrega}>
                <Input type="date" value={prazo} onChange={(e) => setPrazo(e.target.value)} aria-label="Prazo de entrega" />
              </Field>
              {etapa === "orcamento" && (
                <Field label="Aos cuidados de">
                  <input value={aos} onChange={(e) => setAos(e.target.value)} aria-label="Aos cuidados de" />
                </Field>
              )}
              <Field label="Canal de venda" req error={erros.canal_id}>
                <Select value={canal} onChange={(e) => setCanal(e.target.value)} options={(canais.data ?? []).map((c) => ({ value: c.id, label: c.nome }))} aria-label="Canal de venda" />
              </Field>
              <Field como="div" label="Campanha" error={erros.campanha_roi_id}>
                {campanha ? <div className="campanha-roi">
                  <span>{campanha.nome}</span>
                  <button type="button" className="btn sm" onClick={() => setCampanha(null)}>Remover campanha</button>
                </div> : <BuscaSelect label="Buscar campanha" placeholder="Buscar campanha" min={0}
                  buscar={async (q) => (await api.call(api.client.GET("/marketing/campanhas-roi/opcoes", { params: { query: { q, per_page: 20 } } }))).items ?? []}
                  render={(c) => c.nome} onPick={setCampanha} />}
              </Field>
              <Field label="Centro de custo">
                <Select value={cc} onChange={(e) => setCc(e.target.value)} placeholder="Nenhum" options={ativosOuAtual(centros.data, cc).map((c) => ({ value: c.id, label: c.nome }))} aria-label="Centro de custo" />
              </Field>
              {etapa === "venda" && !id && (
                <Field label="Tipo da venda">
                  <Select value={tipo} onChange={(e) => setTipo(e.target.value as "produto")} options={[{ value: "produto", label: "Venda de produtos" }, { value: "servico", label: "Venda de serviços" }]} aria-label="Tipo da venda" />
                </Field>
              )}
              {etapa === "orcamento" && (
                <Field label="Introdução da proposta" span={4} hint="Texto que abre a proposta enviada ao cliente. Deixe em branco para não usar.">
                  <textarea rows={3} value={intro} onChange={(e) => setIntro(e.target.value)} aria-label="Introdução da proposta" />
                </Field>
              )}
            </div>
            <CamposExtrasInputs entidade={etapa} valores={extras} onChange={setExtras} erros={erros} />
        </details>
      </section>
    </div>
  );

  const passoItens = (
    <div className="passo entra">
      <div className="passo-h">
        <h2 tabIndex={-1} ref={tituloRef}>
          Itens do pedido
        </h2>
        <p>Produtos e serviços, com variação, quantidade, tipo de preço e desconto por linha. Abaixo, o frete e a entrega.</p>
      </div>
      {!id && !travado && <ComecarDeModelo etapa={etapa} onPick={aplicarModelo} />}
      {tipo === "produto" ? [secItens("produto"), secItens("servico")] : [secItens("servico"), secItens("produto")]}
          <section className={`fsec reveal ${travado ? "travada" : ""}`} id="p-transp">
            <header>
              <h2>Transporte</h2>
              <p>Valor do frete e a transportadora que faz a entrega.</p>
            </header>
            <div className="fgrid g4">
              <Field como="div" label="Transportadora" span={2}>
                {transp ? (
                  <CampoEscolhido nome={transp.nome} campo="Transportadora" rotulo="Alterar transportadora" onLimpar={travado ? undefined : () => setTransp(null)} />
                ) : (
                  <BuscaSelect label="Transportadora" placeholder="Digite para buscar" buscar={buscarTransportadoras} render={(p, q) => <Destaque texto={p.nome} q={q} />} onPick={(p) => setTransp({ id: p.id, nome: p.nome })} />
                )}
              </Field>
              {money("Valor do frete", frete, setFrete, erros.frete)}
              {!travado && tipo === "produto" && (
                <div className="f">
                  <span aria-hidden="true">&nbsp;</span>
                  <button type="button" className="btn" onClick={() => setCotando(true)} data-testid="cotar-frete">Cotar frete</button>
                </div>
              )}
            </div>
            {cotando && (
              <Suspense fallback={null}>
                <CotarFrete
                  aberto={cotando}
                  loja={lojaDoc}
                  aoFechar={() => setCotando(false)}
                  valorPedido={arred(totProd + totServ - descValor)}
                  itens={linhas.filter((l) => l.tipo === "produto" && l.item_id).map((l) => ({ item_id: l.item_id, quantidade: String(qtdBase(l) || (l.embalagem?.fator ?? 1)) }))}
                  cepInicial={async () => {
                    if (end.cep) return end.cep;
                    if (!cliente) return "";
                    const c = await api.call(api.client.GET("/clientes/{id}", { params: { path: { id: cliente.id } } }));
                    return enderecoPrincipal(c.enderecos)?.cep ?? "";
                  }}
                  aoEscolher={(valor, rotulo) => { setFrete(valor); toast(`Frete de ${rotulo} aplicado.`); }}
                />
              </Suspense>
            )}
            <label className="ck" style={{ marginTop: 12 }}>
              <input type="checkbox" checked={comEnd} onChange={(e) => (setComEnd(e.target.checked), e.target.checked && !end.logradouro && prefillEnd())} disabled={travado} /> Informar endereço de entrega
              <small className="muted"> · mostra o endereço de entrega no pedido</small>
            </label>
            {comEnd && (
              <div className="fgrid g4" style={{ marginTop: 10 }}>
                {(
                  [
                    ["cep", "CEP"],
                    ["logradouro", "Logradouro"],
                    ["numero", "Número"],
                    ["complemento", "Complemento"],
                    ["bairro", "Bairro"],
                    ["cidade", "Cidade"],
                    ["uf", "UF"],
                  ] as [keyof End, string][]
                ).map(([k, l]) => (
                  <Field key={k} label={l} span={k === "logradouro" ? 2 : undefined}>
                    <input value={end[k] ?? ""} onChange={(e) => setEnd({ ...end, [k]: e.target.value })} aria-label={`Entrega: ${l}`} disabled={travado} />
                  </Field>
                ))}
              </div>
            )}
            {comEnd && (
              <>
                <label className="ck ck-toque" style={{ marginTop: 12 }}>
                  <input type="checkbox" checked={entregaNaNFe} onChange={(e) => setEntregaNaNFe(e.target.checked)} disabled={travado} data-testid="entrega-na-nfe" /> Informar o local de entrega na NF-e
                </label>
                <small className="muted ck-dica">A NF-e gerada desta venda inclui este endereço como local de entrega, com o CPF/CNPJ do cliente (e a IE, quando aplicável).</small>
              </>
            )}
          </section>

    </div>
  );

  // PERM-16b: o quadro só existe para quem tem crédito liberado. A conferência grava como o «Salvar» (etapa e situação reais, sem
  // número) e desfaz; só vale para documento novo: no salvo, o saldo já desconta o que ele reservou. Com o código de gerente
  // digitado nada se prevê: quem libera é o código, sem gastar crédito
  const creditos = regras.data?.creditos ?? [];
  const quadroCredito = creditos.length > 0 && !travado && (
    <Suspense fallback={null}>
      <CreditoNaVenda etapa={etapa} creditos={creditos} clienteId={cliente?.id ?? ""} corpo={!id && !gerente && cliente && linhas.length && can(etapa === "venda" ? "vendas.vendas.criar" : "vendas.orcamentos.criar") ? { ...montarCorpo(), numero: undefined } : null} />
    </Suspense>
  );

  const passoPagamento = (
    <div className="passo entra">
      <div className="passo-h">
        <h2 tabIndex={-1} ref={tituloRef}>
          Forma de pagamento do cliente
        </h2>
        <p>Confira o total e confirme a condição. A condição do cliente é sugerida automaticamente, mas só é aplicada após a confirmação.</p>
      </div>
          <section className={`fsec reveal ${travado ? "travada" : ""}`} id="p-total">
            <header>
              <h2>Total</h2>
              <p>Soma dos itens e o desconto sobre o total.</p>
            </header>
            <div className="fgrid g4">
              <Field label="Produtos">
                <input className="num" value={brl(totProd)} readOnly aria-label="Total de produtos" />
              </Field>
              <Field label="Serviços">
                <input className="num" value={brl(totServ)} readOnly aria-label="Total de serviços" />
              </Field>
              <Field como="div" label="Desconto" error={erros.desconto}>
                <div style={{ display: "flex", alignItems: "center" }}>
                  <Input className="num" inputMode="decimal" value={desc} onChange={(e) => setDesc(e.target.value)} aria-label="Desconto" style={{ flex: 1 }} disabled={travado} />
                  <span className="seg-r">
                    <button type="button" aria-pressed={descTipo === "valor"} onClick={() => setDescTipo("valor")} disabled={travado}>
                      R$
                    </button>
                    <button type="button" aria-pressed={descTipo === "percentual"} onClick={() => setDescTipo("percentual")} disabled={travado}>
                      %
                    </button>
                  </span>
                </div>
              </Field>
              <Field label="Cupom" error={erros.cupom_codigo || promo.cupomErro} hint={promo.totalCupom > 0 ? `Cupom aplicado: − ${brl(promo.totalCupom)}` : "Código de desconto, se o cliente tiver"}>
                <Input value={cupom} onChange={(e) => setCupom(e.target.value.toUpperCase())} aria-label="Cupom de desconto" autoCapitalize="characters" autoComplete="off" disabled={travado} data-testid="cupom" />
              </Field>
              {promo.totalPromocao > 0 && (
                <Field label="Desconto promocional" hint="Já incluído nos totais acima, rateado nos itens">
                  <input className="num" value={`− ${brl(promo.totalPromocao)}`} readOnly aria-label="Desconto promocional" data-testid="desconto-promocional" />
                </Field>
              )}
              <Field label="Valor total">
                <input className="num" value={brl(total)} readOnly aria-label="Valor total" style={{ fontWeight: 600 }} />
              </Field>
              {quadroCredito && <div style={{ gridColumn: "1 / -1" }}>{quadroCredito}</div>}
              {avisosRegras.length > 0 && (
                <div role="status" style={{ gridColumn: "1 / -1" }}>
                  {avisosRegras.map((m) => (
                    <small key={m} className="hint" style={{ display: "block" }}>
                      {m}
                    </small>
                  ))}
                </div>
              )}
              {pedeGerente && (
                <Field label="Código de gerente" error={erros.codigo_gerente} hint={erros.cliente_bloqueado ? "O cliente está bloqueado para vendas: o código de gerente libera apenas esta venda e fica registrado no histórico." : pedeLimite ? "O limite de crédito do cliente foi atingido: o código de gerente libera esta venda. Também autoriza desconto acima do seu limite e preço abaixo do custo." : "Autoriza o desconto acima do seu limite, o preço abaixo do custo ou a venda acima do limite de crédito do cliente"}>
                  <Input type="password" value={gerente} onChange={(e) => setGerente(e.target.value)} aria-label="Código de gerente" autoComplete="off" autoFocus />
                </Field>
              )}
            </div>
            {etapa === "orcamento" && (
              <div className="cfg-row" style={{ marginTop: 6 }}>
                <div>
                  <b>Exibir valor total na impressão</b>
                  <small>Desativado, a impressão é gerada sem o valor total.</small>
                </div>
                <Switch checked={exibirTotal} onChange={setExibirTotal} label="Exibir valor total na impressão" />
              </div>
            )}
          </section>

          {pag.secao(travado, erros, "Condição de pagamento, forma e parcelas. Na venda, as parcelas geram contas a receber conforme a situação selecionada.")}
      {!edicao && <ConfirmaPagamento confirmado={pagOk} resumo={confirmaTexto} aoConfirmar={() => setConfTotal(total)} />}
    </div>
  );

  const passoRevisar = (
    <div className="passo entra">
      <div className="passo-h">
        <h2 tabIndex={-1} ref={tituloRef}>
          Revisão {edicao ? "das alterações" : etapa === "orcamento" ? "do orçamento" : "da venda"}
        </h2>
        <p>Confira o pedido. «Editar» abre a etapa correspondente; as observações ficam aqui.</p>
      </div>
      <Revisao
        aoEditar={irPara}
        blocos={[
          {
            titulo: "Cliente",
            passo: 0,
            corpo: (
              <>
                {nomeCli || "—"}
                {f?.documento_formatado ? ` · ${f.documento_formatado}` : ""}
                <br />
                <span className="muted">
                  {E.Nome} nº {numeroTxt} · {fmtDiaISO(data)}
                  {sitAtual ? ` · ${sitAtual.nome}` : ""}
                  {prazo ? ` · entrega até ${fmtDiaISO(prazo)}` : ""}
                </span>
                {lanca && (
                  <>
                    <br />
                    <small className="lanca">
                      Ao salvar: <b>{lanca}</b>
                    </small>
                  </>
                )}
              </>
            ),
          },
          {
            titulo: "Produtos e serviços",
            passo: 1,
            corpo: (
              <>
                {prod.length} {prod.length === 1 ? "produto" : "produtos"} ({brl(totProd)}){serv.length > 0 && ` e ${serv.length} ${serv.length === 1 ? "serviço" : "serviços"} (${brl(totServ)})`}
                <br />
                <span className="muted">
                  {freteV > 0 ? `Frete ${brl(freteV)}` : "Sem frete"}
                  {transp ? ` · ${transp.nome}` : ""}
                  {comEnd && end.logradouro ? ` · entrega em ${end.logradouro}${end.numero ? `, ${end.numero}` : ""}` : ""}
                </span>
              </>
            ),
          },
          {
            titulo: "Pagamento",
            passo: 2,
            corpo: (
              <>
                {descValor > 0 && `Desconto ${brl(descValor)} · `}
                <b>Valor total {brl(total)}</b>
                <br />
                <span className="muted">{pc.condicao === "sem" ? "Sem parcelas" : confirmaTexto}</span>
              </>
            ),
          },
        ]}
      />
      {quadroCredito}
      <section className="fsec reveal" id="p-obs">
        <header>
          <h2>Observações e anexos</h2>
          <p>Conteúdo impresso e informações de uso interno. Os anexos ficam disponíveis na tela do documento após salvar.</p>
        </header>
        <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
          <Field label="Observação" error={erros.observacoes}>
            <Textarea rows={3} value={obs} onChange={(e) => setObs(e.target.value)} placeholder="Impresso no documento" aria-label="Observação" />
          </Field>
          <Field label="Observação interna" error={erros.observacoes_internas}>
            <Textarea rows={3} value={obsInt} onChange={(e) => setObsInt(e.target.value)} placeholder="Uso interno, não sai na impressão" aria-label="Observação interna" />
          </Field>
        </div>
      </section>
    </div>
  );

  const salvaAqui = edicao || passo === 3;

  return (
    <>
    {/* fora da seção: digitar no nome do vendedor não conta como edição do pedido */}
    {novoVendedor && (
      <Suspense fallback={null}>
        <VendedorNovo aoFechar={() => setNovoVendedor(false)} aoCadastrar={(f) => (setVendedor(f.id), setTocou(true), setNovoVendedor(false))} />
      </Suspense>
    )}
    <section className="view-form" onInput={() => setTocou(true)}>
      {saida.node}
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to={E.rota} className="back">
              <ArrowLeft className="ic sm" /> {E.plural}
            </Link>
          </div>
          <h1>{id ? `Editar ${E.nome} nº ${numero}` : etapa === "venda" ? (tipo === "servico" ? "Nova venda de serviço" : "Nova venda") : "Novo orçamento"}</h1>
          <div className="sub">{existente.data?.loja_nome ?? me.data?.loja_atual?.nome}</div>
        </div>
      </div>
      {/* UX-48: situações, canais, formas de pagamento, centros de custo e os textos padrão alimentam campos do formulário: uma faixa só para o conjunto */}
      <ErroApoio consultas={[[situacoes, OQUE.situacoes], [canais, OQUE.canais], [formas, OQUE.formas], [centros, OQUE.centros], [config, OQUE.configVendas]]} />
      <div className="form-layout passos">
        <div className="passos-lado reveal">
          <Trilha
            passos={[
              { sub: subTrilha[0], ok: oks[0] },
              { sub: subTrilha[1], ok: oks[1] },
              { sub: subTrilha[2], ok: oks[2] },
              { sub: subTrilha[3], ok: false },
            ]}
            atual={passo}
            livre={livre}
            aoIr={irPara}
          />
          <ResumoLado
            d={{
              cliente: nomeCli || "—",
              produtos: linhas.length ? brl(totProd) : "—",
              servicos: linhas.length ? brl(totServ) : "—",
              frete: freteV > 0 ? brl(freteV) : "—",
              desconto: descValor > 0 ? `−${brl(descValor)}` : "—",
              total: brl(total),
              pagamento: pagOk ? pagTexto : "—",
              faltas: edicao ? [] : faltas,
            }}
          />
        </div>
        <div className="form-body">
          {travado && (
            <div className="note warn travado-aviso" data-testid="aviso-travado">
              <Lock className="ic" />
              <div>
                Algumas informações não podem ser alteradas, pois esta venda está na situação <b>{existente.data?.situacao.nome}</b>. Para alterar itens, transporte, total ou pagamento, altere antes a situação.
              </div>
            </div>
          )}
          {erroSalvar && (
            <div className="note dan" role="alert" data-testid="erro-salvar">
              <div>
                <b>Não foi possível salvar.</b> {erroSalvar}
              </div>
            </div>
          )}
          {id && recusa && <PedirAlteracao tipo="venda" alvoId={id} recusa={recusa} />}
          {passo === 0 ? passoCliente : passo === 1 ? passoItens : passo === 2 ? passoPagamento : passoRevisar}
          <div className="kb">
            <span>
              <span className="kbd">Ctrl Enter</span> continuar
            </span>
            <span>
              <span className="kbd">Ctrl S</span> salvar (na etapa 4, ou em qualquer etapa na edição)
            </span>
          </div>
        </div>
      </div>
      <div className="savebar passos-bar">
        <span className="muted st">
          {Object.keys(erros).length ? <span style={{ color: "var(--danger)" }}>Confira os campos destacados</span> : <>Passo {passo + 1} de 4 · {nItens}</>}
        </span>
        <div className="actions">
          <span className="muted" style={{ alignSelf: "center", fontSize: 12 }}>
            Valor total
          </span>
          <b className="num" style={{ fontSize: 20, alignSelf: "center", marginRight: 8 }} data-testid="total-pedido">
            {brl(total)}
          </b>
          {passo > 0 && !edicao && (
            <button className="btn" type="button" onClick={() => setPasso(passo - 1)} data-testid="passo-voltar">
              <ArrowLeft className="ic" />
              Voltar
            </button>
          )}
          <Link to={id ? `${E.rota}/$id` : E.rota} params={id ? { id } : undefined} className="btn ghost">
            Cancelar
          </Link>
          {salvaAqui ? (
            <button className="btn primary" onClick={salvar} disabled={salvando} data-testid="salvar-pedido">
              {salvando ? "Salvando…" : id ? "Atualizar" : "Cadastrar"} <span className="kbd">Ctrl S</span>
            </button>
          ) : (
            <button className="btn primary" type="button" onClick={continuar} aria-disabled={oks[passo] ? undefined : true} title={oks[passo] ? undefined : MOTIVOS[passo]} data-testid="passo-continuar">
              {oks[passo] ? (
                <>
                  <span className="rotulo-longo">Continuar: </span>
                  {NOMES_PASSOS[passo + 1]} <ArrowRight className="ic" />
                </>
              ) : (
                <>
                  <Lock className="ic" />
                  {MOTIVOS[passo]}
                </>
              )}
            </button>
          )}
        </div>
      </div>
    </section>
    </>
  );
}
