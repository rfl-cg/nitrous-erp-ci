// A lista de clientes, fornecedores e transportadoras no celular (CEL-04): em ordem de agenda (A–Z, índice lateral, páginas do servidor);
// com texto ou outra ordem, lista corrida. Sem sinal, o vendedor vê a carteira salva no aparelho. As regras (permissão, filtros,
// ações em lote, exportação, visões) são as da lista do computador.
import { DotsThreeVertical, DownloadSimple, Envelope, FileCode, GitMerge, ListChecks, Phone, Prohibit, ShoppingCart, Trash, UploadSimple, UserPlus, UserSwitch, CheckCircle, Columns, WhatsappLogo } from "@phosphor-icons/react";
import { onlineManager, useQuery } from "@tanstack/react-query";
import { Navigate, useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useState, useSyncExternalStore } from "react";
import { useDebouncedValor } from "../../lib/debounce";
import { brl, compraSituacaoLabel, dataBR, digits, iniciais } from "../../lib/format";
import { hojeISO } from "../../lib/datas.ts";
import { useFuncionariosOpcoes } from "../../lib/listas-apoio";
import { OQUE } from "../../lib/nomes-apoio";
import { escopoDe } from "../../lib/offline/armazem";
import { ehErroDeRede } from "../../lib/offline/rede";
import { api, session, useCan, useMe } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { soSemelhantes, tituloSemelhantes } from "../../lib/trechos";
import { useListaPaginada } from "../../lib/useListaPaginada";
import { linkWhatsApp } from "../../lib/whatsapp";
import { ehVendedor } from "../../shell/modo-campo";
import { confirmaExclusao } from "../../ui/BarraMassa";
import { ErroOpcoes, FaixaErro } from "../../ui/ErroCarregar";
import { RodapeTarefa } from "../../ui/celular/Barra";
import { fonteLocal } from "../../ui/celular/az";
import { SemConexao } from "../../ui/celular/Estados";
import { FolhaDeAcoes, FolhaDeFiltros, type AcaoDaFolha } from "../../ui/celular/Folha";
import { Linha, type LinhaProps } from "../../ui/celular/Linha";
import { ListaAZ } from "../../ui/celular/ListaAZ";
import { BuscaCelular, ListaCelular } from "../../ui/celular/ListaCelular";
import { Pilulas, type Pilula } from "../../ui/celular/Pilulas";
import { Tela } from "../../ui/celular/Tela";
import { Topo, TopoSelecao, type AcaoTopo } from "../../ui/celular/Topo";
import { useSelecao } from "../../ui/celular/useSelecao";
import { Microfone } from "../../ui/Microfone";
import { Empty, Field, Input, Select, useConfirm } from "../../ui/ui";
import { useExportarLista } from "../../ui/useExportarLista";
import { PAPEIS, UFS, type TipoPessoaRota } from "../cadastros/comum";
import { impedimentoDoLote } from "../cadastros/lote";
import { FiltroCampoExtra, paresCampo, type FiltroCampo } from "../cadastros/FiltroCampoExtra";
import { ENTIDADE_ROTA, FILTROS_VAZIOS, filtrosDaVisao, useMassaPessoas, useNotasFornecedor, type Filtros, type Notas } from "../cadastros/PessoasListaDados";
import { AVISO_VISAO_PARCIAL, nota1 } from "../estoque/NotaFornecedor";
import { useEtiquetas } from "../marketing/Etiquetas";
import { useAgendaDoServidor, useCarteiraDoAparelho, type FiltrosAgenda, type PessoaDaLista } from "./cliente-agenda";
import { type ClienteCampo } from "./cliente";
import { consultarClientes } from "./clientes-local";
import { ComVender } from "./cliente-vender";
import { useRotaCampo } from "./rota-local";
import "../cadastros/cadastro-celular.css";

const DuplicadosMesclar = lazy(() => import("../cadastros/DuplicadosMesclar").then((m) => ({ default: m.DuplicadosMesclar })));
const VisoesMenu = lazy(() => import("../../ui/VisoesMenu"));

/** «Sem compras há 30 dias»: o prazo da pílula e do destaque na linha. */
const DIAS_SEM_COMPRA = 30;

type Pilulado = "todos" | "inadimplentes" | "sem_compras" | "proximas";
type Ordem = { campo: string; ordem: "asc" | "desc" };
type Guardado = { q: string; f: Filtros; ordem: Ordem; pilula: Pilulado; alcance: "" | "carteira" | "todos"; visao: string | null; colunas: string[] };
const INICIAL: Guardado = { q: "", f: FILTROS_VAZIOS, ordem: { campo: "nome", ordem: "asc" }, pilula: "todos", alcance: "", visao: null, colunas: [] };
// o «voltar» da ficha reencontra a busca e os filtros; por pessoa, loja e cadastro, e só enquanto o app está aberto
const guardados = new Map<string, Guardado>();

const ORDENS = [
  { value: "nome:asc", label: "Nome (A–Z)" },
  { value: "nome:desc", label: "Nome (Z–A)" },
  { value: "codigo:asc", label: "Código, menor primeiro" },
  { value: "codigo:desc", label: "Código, maior primeiro" },
  { value: "documento:asc", label: "Documento" },
  { value: "cidade:asc", label: "Cidade" },
  { value: "criado_em:desc", label: "Cadastrados por último" },
  { value: "criado_em:asc", label: "Cadastrados primeiro" },
];

const diasDesde = (dia: string) => Math.max(0, Math.round((Date.parse(hojeISO()) - Date.parse(dia)) / 86_400_000));

export default function ListaDeCadastrosCelular({ rota }: { rota: TipoPessoaRota }) {
  const me = useMe().data;
  if (!me) return null;
  const chave = `${me.user_id}:${me.loja_atual.id}:${rota}`;
  return <Lista key={chave} rota={rota} chave={chave} me={me} />;
}

/** `/campo/clientes`: a mesma lista dentro da venda externa, que abre sem sinal. */
export function CampoClientes() {
  return useModoUI() === "celular" ? <ListaDeCadastrosCelular rota="clientes" /> : <Navigate to="/cadastros/clientes" replace />;
}

function Lista({ rota, chave, me }: { rota: TipoPessoaRota; chave: string; me: NonNullable<ReturnType<typeof useMe>["data"]> }) {
  const cfg = PAPEIS[rota];
  const clientes = rota === "clientes";
  const can = useCan();
  const nav = useNavigate();
  const { confirm, node: confirmNode } = useConfirm();

  const [estado, setEstado] = useState<Guardado>(() => guardados.get(chave) ?? INICIAL);
  // a lista já mexida (na volta da ficha ou quando a internet volta) não perde a busca e os filtros para a visão padrão;
  // o menu de visões só lê isto ao montar
  const retomada = estado !== INICIAL ? { id: estado.visao } : undefined;
  useEffect(() => void guardados.set(chave, estado), [chave, estado]);
  const muda = (m: Partial<Guardado>) => setEstado((e) => ({ ...e, ...m }));
  const { q, f, ordem, pilula } = estado;
  const termo = useDebouncedValor(q.trim(), 300);

  // carteira: o vendedor com clientes próprios começa nela; os demais, em todos
  const eu = clientes && ehVendedor(me) ? me.funcionario_id : undefined;
  const propria = useQuery({
    queryKey: [rota, "letras", { vendedor_id: eu }],
    enabled: !!eu,
    networkMode: "always",
    queryFn: () => api.call(api.client.GET("/clientes/letras", { params: { query: { vendedor_id: eu } as never } })),
  });
  const temCarteira = !!eu && (propria.data?.total ?? 0) > 0;
  const naCarteira = temCarteira && !f.vendedor_id && estado.alcance !== "todos";
  const esperandoCarteira = !!eu && propria.isLoading;

  const base: FiltrosAgenda = {};
  for (const [k, v] of Object.entries(f)) if (v && k !== "q") base[k] = v;
  if (naCarteira) base.vendedor_id = eu!;
  const daPilula: FiltrosAgenda = pilula === "inadimplentes" ? { situacao: "atrasado" } : pilula === "sem_compras" ? { sem_compra_dias: DIAS_SEM_COMPRA } : {};
  const filtros: FiltrosAgenda = { ...base, ...daPilula, ...(clientes ? { compras: true } : {}) };

  const emOrdemDeAgenda = !termo && ordem.campo === "nome" && ordem.ordem === "asc" && pilula !== "proximas";
  const agenda = useAgendaDoServidor(rota, filtros, emOrdemDeAgenda && !esperandoCarteira);
  const conectado = useSyncExternalStore((f) => onlineManager.subscribe(f), () => onlineManager.isOnline());
  // com o aparelho conectado, a falha de rede não é «sem internet»: há «Tentar novamente» e as ações continuam
  const falhou = conectado && agenda.letras.data === undefined && !!agenda.letras.error && ehErroDeRede(agenda.letras.error);
  const semInternet = clientes && !conectado;
  const doAparelho = useCarteiraDoAparelho(clientes && (!conectado || falhou) && !termo);
  // a lista do aparelho: sem internet, ou quando a consulta falha e há clientes salvos para mostrar
  const offline = semInternet || (clientes && falhou && !!doAparelho.data?.items.length);

  // as contagens das pílulas são as do mesmo alcance da lista; a que a pessoa não pode ver não aparece
  const contar = (extra: FiltrosAgenda, ligada: boolean) => ({
    queryKey: [rota, "letras", { ...base, ...extra }],
    enabled: ligada && !offline && !esperandoCarteira,
    queryFn: () => api.call(api.client.GET("/clientes/letras", { params: { query: { ...base, ...extra } as never } })),
    retry: false,
  });
  // erro-silencioso: só a quantidade da pílula; a lista tem o erro próprio
  const todos = useQuery(contar({}, clientes));
  // erro-silencioso: só a quantidade da pílula; a lista tem o erro próprio
  const atrasados = useQuery(contar({ situacao: "atrasado" }, clientes && !f.situacao));
  // erro-silencioso: só a quantidade da pílula; a lista tem o erro próprio
  const semCompras = useQuery(contar({ sem_compra_dias: DIAS_SEM_COMPRA }, clientes && can("vendas.vendas.ver")));
  // acesso de suporte: nada do que a tela lê ou mostra fica no aparelho de quem atende
  const verRota = clientes && can("rotas.visitar") && !session.suporte;
  const rotaCampo = useRotaCampo(verRota ? escopoDe(me) : undefined);
  const proximas = paradasFuturas(rotaCampo.dias);

  // lista corrida: busca por relevância ou outra ordem
  const corrida = !emOrdemDeAgenda && !(pilula === "proximas" && !termo);
  const parametros = { ...filtros, ...(termo ? { q: termo } : { sort: ordem.campo === "nota" ? "nome" : ordem.campo, order: ordem.ordem }) };
  const busca = useListaPaginada(
    [rota, "lista-celular", parametros],
    async (page, per_page) => {
      try {
        return await api.call(api.client.GET(`/${rota}` as "/clientes", { params: { query: { ...parametros, page, per_page } as never } }));
      } catch (x) {
        if (!clientes || session.suporte || !ehErroDeRede(x)) throw x;
        const r = await consultarClientes(escopoDe(me), { termo, page, per_page });
        return { items: r.items.map(doAparelhoParaLinha), total: r.total, page, per_page } as never;
      }
    },
    { enabled: corrida && !esperandoCarteira },
  );

  const carregados = (busca.data?.items ?? []) as PessoaDaLista[];
  const naTela = corrida ? carregados : agenda.itens;
  // as notas das últimas páginas pedidas (mais ids não cabem no endereço)
  const pedidosDeNota = naTela.map((i) => i.id).slice(-200);
  const { notas, desempenho } = useNotasFornecedor(rota, pedidosDeNota);
  const avaliados = notas && desempenho.data && !desempenho.isPlaceholderData ? new Set(pedidosDeNota) : undefined;

  const selecao = useSelecao();
  const podeEditar = can(`${cfg.perm}.editar`);
  const podeExcluir = can(`${cfg.perm}.excluir`);
  const podeSelecionar = (podeEditar || podeExcluir) && !offline;
  // a seleção de «todos» vale para o que foi carregado, que pode passar do que a ação em lote aceita
  const impedimento = impedimentoDoLote(selecao.marcados.size, `${cfg.artigo === "a" ? "uma" : "um"} ${cfg.nome}`, cfg.plural);
  const vendedores = useFuncionariosOpcoes();
  const massa = useMassaPessoas(rota, () => [...selecao.marcados], selecao.sair);

  const sortExportar = { campo: ordem.campo, ordem: ordem.ordem };
  const { exportar, baixar, node: exportacaoNode } = useExportarLista({ rota, sort: sortExportar, f: { ...f, q: termo, ...(naCarteira ? { vendedor_id: eu! } : {}), ...(pilula === "inadimplentes" ? { situacao: "atrasado" } : {}), ...(pilula === "sem_compras" ? { sem_compra_dias: String(DIAS_SEM_COMPRA) } : {}) } });

  const [folha, setFolha] = useState<"" | "mais" | "filtros" | "lote" | "vendedor" | "alcance">("");
  const [duplicados, setDuplicados] = useState(false);
  const [semRede, setSemRede] = useState<ClienteCampo | null>(null);
  const fechar = () => setFolha("");

  const abrir = (id: string) => void nav({ to: `/cadastros/${rota}/${id}` as never });
  const linhaDe = (p: PessoaDaLista) => (
    <Linha
      {...dadosDaLinha(p, rota, notas, avaliados)}
      inicio={<span className="cl-ini" aria-hidden="true">{iniciais(p.nome)}</span>}
      href={`/cadastros/${rota}/${p.id}`}
      aoTocar={() => abrir(p.id)}
      selecao={selecao.daLinha(p.id)}
      aoSegurar={podeSelecionar ? () => selecao.entrar(p.id) : undefined}
    />
  );
  const linhaLocal = (c: ClienteCampo) => (
    <Linha
      titulo={c.nome}
      secundaria={[c.provisorio && "Cadastro não enviado", c.documentoFormatado, c.cidade && `${c.cidade}/${c.uf}`].filter(Boolean).join(" · ")}
      inicio={<span className="cl-ini" aria-hidden="true">{iniciais(c.nome)}</span>}
      aoTocar={() => setSemRede(c)}
    />
  );
  const marca = (p: PessoaDaLista) => `${selecao.ativa}:${selecao.marcados.has(p.id)}:${notas?.get(p.id) ?? ""}:${!!avaliados?.has(p.id)}`;

  const filtrosValendo = Object.entries(f).filter(([k, v]) => v && k !== "q").length + (ordem.campo !== "nome" || ordem.ordem !== "asc" ? 1 : 0);
  const comFiltro = !!(termo || filtrosValendo || pilula !== "todos");
  const vazio = (
    <Empty
      title={comFiltro ? "Nenhum resultado com esses filtros" : `Cadastre ${cfg.artigo} primeir${cfg.artigo} ${cfg.nome}`}
      text={comFiltro ? "Tente outra busca ou limpe os filtros." : rota === "transportadoras" ? undefined : "Ou importe de uma planilha já utilizada."}
      action={
        comFiltro ? (
          <button type="button" className="btn ghost" onClick={() => setEstado({ ...INICIAL, alcance: estado.alcance })}>Limpar filtros</button>
        ) : can(`${cfg.perm}.criar`) ? (
          <button type="button" className="btn" onClick={() => void nav({ to: `/cadastros/${rota}/novo` as never })}>Novo {cfg.nome}</button>
        ) : undefined
      }
    />
  );

  const total = offline ? doAparelho.data?.total : corrida ? busca.data?.total : agenda.total;
  const subtitulo = total === undefined || pilula === "proximas" ? undefined : offline ? `${total} no aparelho` : naCarteira ? `${total} na sua carteira` : `${total} ${total === 1 ? cfg.nome : cfg.plural}`;

  const acoesTopo: [AcaoTopo?, AcaoTopo?] = semInternet
    ? []
    : [
        can(`${cfg.perm}.criar`) ? { rotulo: `Novo ${cfg.nome}`, icone: UserPlus, aoTocar: () => void nav({ to: `/cadastros/${rota}/novo` as never }) } : undefined,
        { rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setFolha("mais") },
      ];

  const acoesMais: AcaoDaFolha[] = [
    ...(rota !== "transportadoras" && can(`${cfg.perm}.importar`) ? [{ rotulo: "Importar", icone: UploadSimple, aoTocar: () => void nav({ to: `/cadastros/${rota}/importar` as never }) }] : []),
    // «Próximas visitas» é a rota do aparelho, não um filtro da lista: não há o que exportar dela
    ...(can(`${cfg.perm}.exportar`) && pilula !== "proximas"
      ? [
          { rotulo: "Exportar Excel (.xlsx)", icone: DownloadSimple, aoTocar: () => void exportar("xlsx") },
          { rotulo: "Exportar CSV", icone: DownloadSimple, aoTocar: () => void exportar("csv") },
        ]
      : []),
    ...(clientes && can("cadastros.clientes.exportar")
      ? [{ rotulo: "Exportar e-mails", icone: Envelope, aoTocar: () => void baixar(`/clientes/exportar-emails`, { sucesso: "E-mails exportados", falha: "Não foi possível exportar." }, { pedir: "/clientes/exportar-emails/aprovacao" }) }]
      : []),
    ...(can("fiscal.notas.criar") ? [{ rotulo: "Importar de notas fiscais (XML)", icone: FileCode, aoTocar: () => void nav({ to: "/fiscal/importar-xml", search: { cadastrar: rota } as never }) }] : []),
    ...(can("cadastros.mesclar") && podeEditar ? [{ rotulo: "Possíveis duplicados", icone: GitMerge, aoTocar: () => setDuplicados(true) }] : []),
    ...(can("cadastros.auxiliares.ver") ? [{ rotulo: "Campos extras e tipos", icone: Columns, aoTocar: () => void nav({ to: "/cadastros/auxiliares" }) }] : []),
    ...(podeSelecionar ? [{ rotulo: "Selecionar", icone: ListChecks, aoTocar: () => selecao.entrar() }] : []),
  ];

  const emMassa = (acao: "ativar" | "inativar" | "excluir") => massa.mutate({ acao });
  const acoesLote: AcaoDaFolha[] = [
    ...(podeEditar
      ? [
          { rotulo: "Ativar", icone: CheckCircle, aoTocar: () => emMassa("ativar") },
          { rotulo: "Inativar", icone: Prohibit, aoTocar: () => emMassa("inativar") },
          ...(rota !== "transportadoras" ? [{ rotulo: "Alterar vendedor", icone: UserSwitch, aoTocar: () => setFolha("vendedor") }] : []),
        ]
      : []),
    ...(podeExcluir
      ? [{
          rotulo: "Excluir",
          icone: Trash,
          perigo: true,
          aoTocar: () => void confirmaExclusao({ quantidade: selecao.marcados.size, confirm, confirmarExclusao: { nome: cfg.nome, plural: cfg.plural, detalhe: "Eles deixam de aparecer nas listas e buscas. O histórico é mantido." } }).then((sim) => sim && emMassa("excluir")),
        }]
      : []),
  ];

  const idsAVista = naTela.map((i) => i.id);
  const pilulas: Pilula<Pilulado>[] = [
    { valor: "todos", rotulo: "Todos", quantidade: todos.data?.total },
    ...(atrasados.data ? [{ valor: "inadimplentes" as const, rotulo: "Inadimplentes", quantidade: atrasados.data.total }] : []),
    ...(semCompras.data ? [{ valor: "sem_compras" as const, rotulo: `Sem compras há ${DIAS_SEM_COMPRA} dias`, quantidade: semCompras.data.total }] : []),
    ...(proximas.length ? [{ valor: "proximas" as const, rotulo: "Próximas visitas", quantidade: proximas.length }] : []),
  ];

  // a visão guarda colunas, que o celular não mostra: as da visão aplicada voltam inteiras no «Atualizar»
  const capturar = () => ({
    filtros: Object.fromEntries(Object.entries({ ...f, q, ...(pilula === "inadimplentes" ? { situacao: "atrasado" } : {}) }).filter(([, v]) => v)) as Record<string, string>,
    colunas: estado.colunas,
    ordem: { campo: ordem.campo, sentido: ordem.ordem },
  });
  const aplicar = (v: { filtros: Record<string, string>; colunas: string[] | null; ordem?: { campo: string; sentido: "asc" | "desc" } } | null, visao: string | null) => {
    const g = filtrosDaVisao(v?.filtros ?? {});
    muda({ q: g.q, f: { ...g, q: "" }, ordem: v?.ordem ? { campo: v.ordem.campo, ordem: v.ordem.sentido } : INICIAL.ordem, pilula: "todos", visao, colunas: v?.colunas ?? [] });
  };
  // «Próximas visitas» não passa pela busca nem pelos filtros: digitar ou filtrar sai dela, e entrar nela limpa o texto
  const buscar = (texto: string) => muda({ q: texto, ...(texto.trim() && pilula === "proximas" ? { pilula: "todos" } : {}) });
  const escolherPilula = (v: Pilulado) => {
    const nova = v === pilula ? "todos" : v;
    muda({ pilula: nova, ...(nova === "proximas" ? { q: "" } : {}) });
  };

  return (
    <div className="cad-cel">
    <Tela
      nome={rota}
      testid="lista-celular"
      topo={
        selecao.ativa ? (
          <TopoSelecao
            titulo={`${selecao.marcados.size} ${selecao.marcados.size === 1 ? "selecionado" : "selecionados"}`}
            aoFechar={selecao.sair}
            aoSelecionarTodos={idsAVista.length ? () => selecao.alternarTodos(idsAVista) : undefined}
          />
        ) : (
          <Topo titulo={cfg.titulo} subtitulo={subtitulo} aoTocarSubtitulo={temCarteira && !offline ? () => setFolha("alcance") : undefined} acoes={acoesTopo} />
        )
      }
      rodape={selecao.ativa ? <RodapeTarefa acao={{ rotulo: "Ações dos selecionados", aoTocar: () => setFolha("lote"), carregando: massa.isPending, falta: impedimento ? { texto: impedimento, ir: () => undefined } : undefined }} /> : undefined}
    >
      <div className="cl-tela">
        {semInternet && <SemConexao detalhe="A lista mostra os clientes salvos neste aparelho." />}
        {offline && !semInternet && <FaixaErro refazer={() => void agenda.letras.refetch()} texto="Não foi possível carregar a lista. Estão à vista os clientes salvos neste aparelho." testid="lista-falha" />}
        {!offline && <ErroOpcoes q={propria} oque="a sua carteira" />}
        <BuscaCelular
          rotulo="Nome, telefone ou CNPJ"
          valor={q}
          aoMudar={buscar}
          aoFiltrar={semInternet ? undefined : () => setFolha("filtros")}
          filtrosAtivos={pilula === "proximas" ? 0 : filtrosValendo}
          ditado={<Microfone aoTexto={buscar} />}
        />
        {!offline && (clientes || rota === "fornecedores") && (
          <div className="cl-pilulas">
            {clientes && pilulas.length > 1 && <Pilulas rotulo="Filtro rápido" opcoes={pilulas} valor={pilula} aoEscolher={escolherPilula} />}
            <Suspense fallback={null}>
              <VisoesMenu key={rota} tela={rota as "clientes"} captar={capturar} aplicar={aplicar} retomada={retomada} />
            </Suspense>
          </div>
        )}
        {!offline && rota !== "transportadoras" && <ErroOpcoes q={vendedores} oque={OQUE.vendedores} />}
        <ErroOpcoes q={desempenho} oque="as notas de desempenho dos fornecedores" />
        {notas?.parcial && <p className="cl-semelhantes">{AVISO_VISAO_PARCIAL}</p>}
        {termo && corrida && soSemelhantes(termo, carregados) && <p className="cl-semelhantes" role="status">{tituloSemelhantes(termo)}</p>}

        {offline && !termo ? (
          <ListaAZ
            fonte={fonteLocal(doAparelho.data?.items ?? [], (c) => c.nome)}
            consulta={doAparelho}
            oque="os clientes"
            rotulo={cfg.titulo}
            chave={(c) => c.id}
            linha={linhaLocal}
            vazio={<Empty title="Nenhum cliente salvo neste aparelho" text="Os clientes são salvos quando a venda externa é aberta com conexão à internet." />}
          />
        ) : pilula === "proximas" && !termo ? (
          <ListaCelular
            consulta={rotaCampo}
            oque="as visitas"
            rotulo="Próximas visitas"
            itens={proximas}
            chave={(v) => v.cliente_id}
            linha={(v) => <Linha titulo={v.cliente_nome} secundaria={v.dia === hojeISO() ? "Visita hoje" : `Visita em ${dataBR(v.dia)}`} inicio={<span className="cl-ini" aria-hidden="true">{iniciais(v.cliente_nome)}</span>} href={`/cadastros/clientes/${v.cliente_id}`} aoTocar={() => abrir(v.cliente_id)} />}
            vazio={<Empty title="Nenhuma visita programada" />}
          />
        ) : corrida ? (
          <ListaCelular
            consulta={busca}
            oque={`${cfg.artigo}s ${cfg.plural}`}
            rotulo={cfg.titulo}
            itens={ordem.campo === "nota" && notas ? [...carregados].sort((a, b) => (notas.get(b.id) ?? -1) - (notas.get(a.id) ?? -1)) : carregados}
            chave={(p) => p.id}
            linha={linhaDe}
            marca={marca}
            paginacao={busca}
            vazio={vazio}
          />
        ) : (
          <ListaAZ fonte={agenda.fonte} falha={agenda.falha} consulta={agenda.letras} oque={`${cfg.artigo}s ${cfg.plural}`} rotulo={cfg.titulo} chave={(p) => p.id} linha={linhaDe} marca={marca} vazio={vazio} />
        )}
      </div>

      <FolhaDeAcoes aberta={folha === "mais"} onFechar={fechar} acoes={acoesMais} />
      <FolhaDeAcoes aberta={folha === "lote"} onFechar={() => setFolha((x) => (x === "lote" ? "" : x))} acoes={acoesLote} />
      <FolhaDeAcoes aberta={folha === "vendedor"} titulo="Alterar vendedor" onFechar={fechar} acoes={(vendedores.data ?? []).map((v) => ({ rotulo: v.label, aoTocar: () => massa.mutate({ acao: "trocar_vendedor", vendedor_id: v.value }) }))} />
      <FolhaDeAcoes
        aberta={folha === "alcance"}
        titulo="Clientes na lista"
        onFechar={fechar}
        acoes={[
          { rotulo: "Minha carteira", aoTocar: () => muda({ alcance: "carteira", f: { ...f, vendedor_id: "" } }) },
          { rotulo: "Todos os clientes", aoTocar: () => muda({ alcance: "todos" }) },
        ]}
      />
      {folha === "filtros" && <Filtrar rota={rota} f={f} ordem={ordem} onFechar={fechar} aoAplicar={(novo, o) => (muda({ f: novo, ordem: o, ...(novo.situacao || pilula === "proximas" ? { pilula: "todos" } : {}) }), fechar())} />}

      {semRede && (
        <ComVender>
          {(v) => (
            <FolhaDeAcoes
              aberta
              titulo={semRede.nome}
              onFechar={() => setSemRede(null)}
              acoes={[
                ...(semRede.telefone
                  ? [
                      { rotulo: "Ligar", icone: Phone, aoTocar: () => void (location.href = `tel:${digits(semRede.telefone!)}`) },
                      { rotulo: "WhatsApp", icone: WhatsappLogo, aoTocar: () => void window.open(linkWhatsApp(semRede.telefone!, ""), "_blank", "noreferrer") },
                    ]
                  : []),
                ...(v && !semRede.provisorio ? [{ rotulo: "Vender", icone: ShoppingCart, aoTocar: () => v.vender(semRede) }] : []),
              ]}
            />
          )}
        </ComVender>
      )}
      {duplicados && (
        <Suspense fallback={null}>
          <DuplicadosMesclar rota={rota} open={duplicados} onClose={() => setDuplicados(false)} />
        </Suspense>
      )}
      {confirmNode}
      {exportacaoNode}
    </Tela>
    </div>
  );
}

/** As paradas de hoje em diante da rota baixada, uma vez por cliente. */
function paradasFuturas(dias: ReturnType<typeof useRotaCampo>["dias"]) {
  const vistos = new Set<string>();
  const hoje = hojeISO();
  return dias
    .filter((d) => d.data >= hoje)
    .flatMap((d) => d.paradas.map((p) => ({ cliente_id: p.cliente_id, cliente_nome: p.nome, dia: d.data })))
    .filter((p) => !vistos.has(p.cliente_id) && !!vistos.add(p.cliente_id));
}

/** Um cliente do aparelho no formato de uma linha da lista (só o que o aparelho guarda). */
const doAparelhoParaLinha = (c: ClienteCampo) =>
  ({ id: c.id, nome: c.nome, ativo: true, documento_formatado: c.documentoFormatado ?? "", cidade: c.cidade ?? "", uf: c.uf ?? "", compra_situacao: "liberado" }) as PessoaDaLista;

function dadosDaLinha(p: PessoaDaLista, rota: TipoPessoaRota, notas: Notas | undefined, avaliados: Set<string> | undefined): Pick<LinhaProps, "titulo" | "secundaria" | "valor" | "situacao"> {
  const identificacao = [p.documento_formatado, p.cidade && `${p.cidade}/${p.uf}`].filter(Boolean).join(" · ");
  const dias = p.ultima_compra ? diasDesde(p.ultima_compra) : undefined;
  const compra =
    dias === undefined ? null : dias >= DIAS_SEM_COMPRA ? <span className="cl-alerta">{dias} dias sem compras</span> : <>{dias === 0 ? "Comprou hoje" : dias === 1 ? "Última compra há 1 dia" : `Última compra há ${dias} dias`}</>;
  // como a coluna «Nota» do computador: sem avaliação a linha diz «sem dados», nunca zero
  const nota = rota === "fornecedores" ? notas?.get(p.id) : undefined;
  const desempenho = nota !== undefined && nota !== null ? `Nota ${nota1(nota)}` : avaliados?.has(p.id) ? "Nota: sem dados" : "";
  return {
    titulo: p.nome,
    secundaria: (
      <>
        {!p.ativo && p.vencido ? "Inativo · " : ""}
        {compra ?? (identificacao || "Sem documento")}
        {desempenho ? ` · ${desempenho}` : ""}
      </>
    ),
    valor: p.vencido ? brl(p.vencido) : undefined,
    situacao: p.vencido
      ? { texto: "Vencido", tom: "perigo" }
      : !p.ativo
        ? { texto: "Inativo", tom: "neutro" }
        : rota === "fornecedores" && p.compra_situacao !== "liberado"
          ? { texto: compraSituacaoLabel[p.compra_situacao], tom: p.compra_situacao === "bloqueado" ? "perigo" : "aviso" }
          : undefined,
  };
}

function Filtrar({ rota, f, ordem, onFechar, aoAplicar }: { rota: TipoPessoaRota; f: Filtros; ordem: Ordem; onFechar: () => void; aoAplicar: (f: Filtros, o: Ordem) => void }) {
  const clientes = rota === "clientes";
  const [r, setR] = useState(f);
  const [o, setO] = useState(ordem);
  const vendedores = useFuncionariosOpcoes();
  const etiquetas = useEtiquetas(clientes);
  const campoDe = (v: string): FiltroCampo | null => {
    const [id, ...resto] = v.split(":");
    return id ? { id, valor: resto.join(":") } : null;
  };
  const escolha = (k: keyof Filtros, rotulo: string, opcoes: { value: string; label: string }[], todos = "Todos") => (
    <Field label={rotulo}>
      <Select value={r[k]} onChange={(e) => setR({ ...r, [k]: e.target.value })} placeholder={todos} options={opcoes} />
    </Field>
  );
  return (
    <FolhaDeFiltros aberta onFechar={onFechar} onLimpar={() => aoAplicar(FILTROS_VAZIOS, INICIAL.ordem)} onAplicar={() => aoAplicar(r, o)}>
      <div className="cl-filtros">
        {rota !== "transportadoras" && <ErroOpcoes q={vendedores} oque={OQUE.vendedores} />}
        <Field label="Ordenar por">
          <Select
            value={`${o.campo}:${o.ordem}`}
            onChange={(e) => {
              const [campo, sentido] = e.target.value.split(":");
              setO({ campo, ordem: sentido as Ordem["ordem"] });
            }}
            options={[...ORDENS, ...(rota === "fornecedores" ? [{ value: "nota:desc", label: "Nota de desempenho" }] : [])]}
          />
        </Field>
        {clientes &&
          escolha("situacao", "Situação financeira", [
            { value: "novo", label: "Novos" },
            { value: "em_dia", label: "Em dia" },
            { value: "a_vencer", label: "A vencer" },
            { value: "atrasado", label: "Atrasados" },
          ], "Todas")}
        {escolha("tipo_pessoa", "Tipo", [{ value: "PF", label: "Pessoa física" }, { value: "PJ", label: "Pessoa jurídica" }, { value: "EX", label: "Estrangeiro" }])}
        {escolha("ativo", "Ativo", [{ value: "true", label: "Ativos" }, { value: "false", label: "Inativos" }])}
        {clientes && escolha("venda_situacao", "Situação de venda", [{ value: "liberado", label: "Liberado" }, { value: "em_espera", label: "Em espera" }, { value: "bloqueado", label: "Bloqueado" }], "Todas")}
        {rota !== "transportadoras" && escolha("vendedor_id", "Vendedor", vendedores.data ?? [])}
        <Field label="Código">
          <Input inputMode="numeric" value={r.codigo} onChange={(e) => setR({ ...r, codigo: digits(e.target.value) })} />
        </Field>
        <Field label="E-mail">
          <Input inputMode="email" value={r.email} onChange={(e) => setR({ ...r, email: e.target.value })} />
        </Field>
        <Field label="Telefone/celular">
          <Input inputMode="tel" value={r.telefone} onChange={(e) => setR({ ...r, telefone: e.target.value })} />
        </Field>
        <Field label="Bairro">
          <Input value={r.bairro} onChange={(e) => setR({ ...r, bairro: e.target.value })} />
        </Field>
        <Field label="Cidade">
          <Input value={r.cidade} onChange={(e) => setR({ ...r, cidade: e.target.value })} />
        </Field>
        {escolha("uf", "UF", UFS.map((u) => ({ value: u, label: u })), "Todas")}
        {clientes && escolha("etiqueta_id", "Etiqueta", (etiquetas.data?.items ?? []).map((i) => ({ value: i.id, label: i.nome })), "Todas")}
        <FiltroCampoExtra entidade={ENTIDADE_ROTA[rota]} ligado valor={campoDe(r.campo)} onChange={(c) => setR({ ...r, campo: paresCampo(c)?.[0] ?? (c ? `${c.id}:` : "") })} />
      </div>
    </FolhaDeFiltros>
  );
}
