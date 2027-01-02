import { msgErroLocal } from "../../lib/erro";
import { Microphone, ArrowLeft, ArrowsClockwise, ArrowUUpLeft, Barcode, CaretRight, Truck, Calculator as CalcIcon, ClipboardText, DotsThree, MagnifyingGlass, MapPin, Moon, Package, Presentation, ShoppingCart, SignOut, Storefront, Sun, Tag, Check, Warning, WifiSlash } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { Link, Navigate, Outlet, useNavigate, useRouterState } from "@tanstack/react-router";
import { useSaidaDoFluxo } from "./celular/saida";
import { lazy, Suspense, useEffect, useState, useSyncExternalStore } from "react";
import { brl, horaBR } from "../../lib/format";
import { virgula } from "../../lib/numeros";
import { escopoDe } from "../../lib/offline/armazem";
import { useSemArmazem } from "../../lib/offline/use-sem-armazem";
import { useMotorCampo } from "../../lib/offline/motor";
import { aplicarAtualizacao, iniciarPwa, usePwa } from "../../lib/offline/pwa";
import { msgFalhaAtualizar, useRede } from "../../lib/offline/rede";
import { mostrarAvisoDeSessao, sessaoRecusada, useSessaoRecusada } from "../../lib/offline/sessao-recusada";
import { useArmazem } from "../../lib/store-externo";
import { aquecerCortina, espera, recarregarLoja, telaZerada, trocando, trocarComCortina } from "../../shell/troca";
import { TrocaEspera } from "../../shell/TrocaEspera";
import { guardarRetornoOAuth } from "../../lib/retorno-oauth";
import { avisarSeAparelhoSujo, avisoDeSaida } from "../../lib/offline/saida";
import { gravarSessaoCampo, meConfirmadoPeloServidorEm, session, useCan, useMe } from "../../lib/session";
import { IndicadorBarra } from "../../shell/IndicadorBarra";
import { useModoUI } from "../../shell/modo-ui";
import { Sino } from "../../shell/Sino";
import { ehVendedor, PERM_CAMPO, podeEntregar, podeUsarCampo } from "../../shell/modo-campo";
import { Empty, Sheet, Spinner, useConfirm, useToast } from "../../ui/ui";
import { estadoApresentacao } from "../../lib/apresentacao-estado";
import { useCarrinho } from "./carrinho";
import { pedirBusca } from "./busca-externa";
import { Calculadora } from "./Conta";
import { AbrirFilaDoCampo, ClienteDuplicadoSheet, FaixaSincronia, NotaIOS, SincroniaSheet, useContagemFila } from "./Sincronia";
import { enviadorCampo, useResultados } from "./fila-campo";
import { reenviarAssinaturas } from "./guardados";
import type { ItemFila } from "../../lib/offline/fila";
import { LeitorCodigo } from "./LeitorCodigo";
import { aplicarDaDica, assinarTamanho, larguraEfetiva } from "../../lib/tamanho-tela";
import type { PedidoAssistente } from "../../assistente-ia/eventos";
import "./campo.css";
import "./stepper.css"; // a separação de entregas usa o mesmo desenho sem o componente
import "./catalogo.css";
import "./sincronia.css";
import { gravarPrefs, lerPrefs } from "../../lib/prefs-aparelho";
import { useReiniciarAoTrocar } from "../../lib/useReiniciarAoTrocar";
// CEL-01: no celular o Modo vendedor usa a mesma casca do ERP (uma barra só, Menu e conta); o tablet e o computador não a baixam
import { CascaCelular } from "../../casca-celular-carga";
import { abrirItens, fecharItens, itensAbertos } from "./celular/itens";


// Painel do pedido ao lado do catálogo (VC-11): só carrega quando as duas colunas existem.
// Conversa que opera o ERP (CO-01): o painel do Assistente também abre no Modo vendedor, em tela cheia no celular.
// CD-46: também no app do vendedor. melhor-esforço: o aviso que não carregar (versão nova publicada, sem sinal) não derruba o pedido
const TermosDeUso = lazy(() => import("../../shell/TermosDeUso").catch(() => ({ default: () => null })));
const PainelIA = lazy(() => import("../../assistente-ia/PainelIA"));
const PainelPedido = lazy(() => import("./Pedido").then((m) => ({ default: m.CampoPedido })));
// CEL-05: o carrinho do novo pedido no celular
const ItensFolha = lazy(() => import("./celular/ItensFolha"));
const SincronizaCupom = lazy(() => import("./celular/SincronizaCupom"));
// VU-16: o grupo «Meu dia» da folha «Mais» (lê a rota, a agenda e as metas; só baixa quando a folha abre)
const MaisMeuDia = lazy(() => import("./MaisMeuDia"));
const CommandPalette = lazy(() => import("../../shell/CommandPalette").then((m) => ({ default: m.CommandPalette })));

/** Largura mínima das duas colunas (catálogo + pedido): tablet na horizontal (1024 e 1180); em retrato (820) segue o fluxo do celular. */
const LARGURA_DUAS = 1024;
// A-01: a largura vem em px de CSS efetivos (com o Tamanho da tela), como as media queries reescritas.
const assinarLargura = (f: () => void) => {
  window.addEventListener("resize", f);
  const parar = assinarTamanho(f);
  return () => {
    window.removeEventListener("resize", f);
    parar();
  };
};
const useLargo = () => useSyncExternalStore(assinarLargura, () => larguraEfetiva() >= LARGURA_DUAS, () => false);

const TITULOS: Record<string, string> = { "/campo": "Catálogo", "/campo/pedido": "Pedido", "/campo/revisar": "Revisar pedido", "/campo/rascunhos": "Pedidos", "/campo/entregas": "Entregas", "/campo/rota": "Minha rota", "/campo/hoje": "Hoje", "/campo/sugestao": "Sugestão de pedido", "/campo/metas": "Metas e ranking", "/campo/oportunidades": "Oportunidades", "/campo/contagem": "Contagem de estoque", "/campo/prospeccao": "Prospecção", "/campo/precos": "Preços dos concorrentes" };

/** «08:12» da última vez que o catálogo subiu para o aparelho. */
const horaDe = (iso: string | null) => horaBR(iso, { vazio: "" });

const gravarTema = (theme: "light" | "dark") => {
  document.documentElement.dataset.theme = theme;
  gravarPrefs({ ...lerPrefs(), theme });
};

/**
 * Casca do Modo vendedor (`/campo/*`): sem o dock e sem o cabeçalho do ERP. Barra inferior flutuante com o pedido no centro
 * (Catálogo · pedido · Pedidos · Mais); no tablet ela vira o trilho lateral e, na horizontal, o catálogo ganha o pedido fixo à
 * direita (VC-11). No computador, uma coluna central de 480 px. `/campo/cliente` é a apresentação ao cliente: tela cheia, sem barras.
 *
 * @public carregada pelo nome no roteador
 */
export function CampoLayout() {
  const { data: me } = useMe();
  const path = useRouterState({ select: (s) => s.location.pathname }).replace(/\/$/, "") || "/campo";
  const carrinho = useCarrinho();
  // TAMANHO-62: vindo do ERP, o automático (125% em tela grande) não vale aqui
  useEffect(aplicarDaDica, []);
  const [mais, setMais] = useState(false);
  const [calc, setCalc] = useState(false);
  const [leitor, setLeitor] = useState(false);
  const [assist, setAssist] = useState<PedidoAssistente | null>(null);
  const can = useCan();
  const [tema, setTema] = useState<"light" | "dark">(() => (document.documentElement.dataset.theme === "dark" ? "dark" : "light"));
  const nav = useNavigate();
  const modo = useModoUI();
  const celular = modo === "celular";
  const [busca, setBusca] = useState(false);
  const largo = useLargo();
  const duasColunas = modo === "tablet" && largo && path === "/campo";
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node: confirmacao } = useConfirm();
  const ocupado = useArmazem(trocando); // TROCA-LOJA-62
  const zerada = useArmazem(telaZerada); // TROCA-LOJA-63
  const variasLojas = (me?.lojas.length ?? 0) > 1;
  useEffect(() => {
    if (variasLojas) aquecerCortina();
  }, [variasLojas]);

  const itens = useArmazem(itensAbertos);
  const [itensMontada, setItensMontada] = useState(false); // fica montada depois de aberta, para a saída animar
  if (itens && !itensMontada) setItensMontada(true);
  // fecha a folha «Mais» e a dos itens ao navegar
  useReiniciarAoTrocar(path, () => { setMais(false); fecharItens(); });
  // apresentação ao cliente: enquanto ativa, o «voltar» não escapa dela (veja abaixo e a rota raiz)
  // quem entrou sem acesso ao Modo vendedor não tem apresentação: sem soltar a trava, «Ir para o sistema» voltaria para cá
  const semAcesso = !!me && !podeUsarCampo(me);
  useEffect(() => {
    if (semAcesso) estadoApresentacao.ativa = false;
    else if (path === "/campo/cliente") estadoApresentacao.ativa = true;
  }, [path, semAcesso]);

  // PWA e offline (LX-00a): service worker, catálogo e fila em dia, e o «quem sou eu» guardado para abrir sem sinal
  const rede = useRede();
  const sessaoEncerrada = mostrarAvisoDeSessao(useSessaoRecusada(), rede.online);
  const pwa = usePwa();
  const escopo = me ? escopoDe(me) : undefined;
  const motor = useMotorCampo(escopo, { enviador: escopo ? enviadorCampo(escopo) : undefined, funcionarioId: me?.funcionario_id, entregas: can("vendas.entregas.ver"), depois: escopo ? () => reenviarAssinaturas(escopo) : undefined });
  const fila = useContagemFila(escopo);
  const resultados = useResultados(escopo);
  const [sinc, setSinc] = useState(false);
  // ROB-90: o aparelho que não guarda dados (sem IndexedDB) avisa já no cabeçalho: o pedido sem sinal não ficaria guardado
  const semArmazem = useSemArmazem();
  const sairDoFluxo = useSaidaDoFluxo(me, !semArmazem && !carrinho.naoGuardado);
  const [decidindo, setDecidindo] = useState<ItemFila | null>(null);
  // terminou de subir algo com o app aberto (ou o sinal voltou com cadastro a decidir): mostra o resultado de cada pedido
  useEffect(() => {
    if (rede.online && (resultados.length > 0 || fila.decisoes > 0)) setSinc(true);
  }, [rede.online, resultados.length, fila.decisoes]);
  useEffect(() => iniciarPwa(), []);
  // entrou no /campo vindo do ERP (o «quem sou eu» já estava na cache e não foi perguntado de novo): guarda quem o servidor confirmou, para abrir sem sinal
  useEffect(() => {
    const em = meConfirmadoPeloServidorEm();
    // melhor-esforço: só guarda o «quem sou eu» para abrir sem sinal (a mesma regra de session.ts); a próxima confirmação do servidor grava de novo
    if (me && em) void gravarSessaoCampo(me, em).catch(() => undefined);
  }, [me]);
  useEffect(() => {
    if (pwa.atualizacaoPronta) toast("Nova versão disponível", "ok", { rotulo: "Atualizar", aoTocar: aplicarAtualizacao });
  }, [pwa.atualizacaoPronta, toast, path]);

  const sair = async () => {
    // sair apaga os dados do aparelho: o que o vendedor ainda não enviou se perderia, então ele confirma antes
    const ficam = sessaoRecusada();
    const aviso = await avisoDeSaida(ficam);
    if (aviso && !(await confirm(ficam ? (celular ? "Sair da conta?" : "Sair do Modo vendedor?") : "Sair e excluir os dados deste aparelho?", aviso, ficam ? "Sair" : "Sair e excluir", !ficam))) return;
    avisarSeAparelhoSujo(await session.logout(), toast); // ROB-103: a saída continua; a pessoa sabe se ficou dado no aparelho
    qc.clear();
    nav({ to: "/login" });
  };
  // SESSAO-CAMPO-2: guarda a tela e vai ao login (o pedido em andamento já está no aparelho: a limpeza o mantém)
  const entrarDeNovo = () => {
    guardarRetornoOAuth(window.location.pathname.replace(/\/$/, ""), me?.user_id);
    // sem recarregar: a marca segue posta e a tela de entrar aparece, mesmo que outra aba tenha entrado com outra pessoa (recarregando,
    // o cookie dela entraria direto)
    void nav({ to: "/login" });
  };
  // SESSAO-CAMPO-2: o mesmo aviso no app do vendedor e na apresentação (CAMPO-02), esta com um texto que o cliente pode ler
  const faixaSessao = (depois: string) => (
    <div className="cp-strip w" role="alert" data-testid="campo-sessao-encerrada">
      <Warning className="ic" />
      <span><b>Sua sessão foi encerrada.</b> Entre novamente para continuar.{depois && ` ${depois}`}</span>
      <button type="button" className="btn primary" onClick={entrarDeNovo}>Entrar novamente</button>
    </div>
  );
  if (!me) return <div className="campo"><div className="cp-centro" style={{ minHeight: "100dvh" }}><Spinner /></div></div>;
  // LX-08: quem só conta estoque (sem criar pedido) usa só a tela de contagem, sem catálogo nem barra de pedidos
  const soContagem = !podeUsarCampo(me) && can("estoque.contagens.contar");
  if (soContagem && path !== "/campo/contagem") return <Navigate to="/campo/contagem" replace />;
  if (!podeUsarCampo(me) && !soContagem) {
    return (
      <div className="campo">
        <div className="cp-col">
          {confirmacao}
          <Empty title={celular ? "Sem acesso às vendas" : "Sem acesso ao Modo vendedor"} text="Seu grupo de acesso não permite criar orçamentos nem vendas." action={me.so_campo ? <button className="btn" onClick={() => void sair()}>Sair</button> : <Link className="btn primary" to="/">Ir para o sistema</Link>} />
        </div>
      </div>
    );
  }

  // quem só entrega (sem criar pedido) não tem catálogo nem pedidos: o campo dele abre nas Entregas
  const soEntrega = !can(PERM_CAMPO) && podeEntregar(me);
  if (soEntrega && (path === "/campo" || path === "/campo/pedido" || path === "/campo/revisar" || path === "/campo/rascunhos")) return <Navigate to="/campo/entregas" replace />;
  // apresentação ao cliente: sem cabeçalho, sem barra, sem trilho (a saída é só pelo «Sair» segurado)
  if (path === "/campo/cliente") return <>{sessaoEncerrada && faixaSessao("")}<Outlet /></>;
  // «voltar» do aparelho: continua na apresentação (menos no «Entrar de novo», que vai ao login com esta casca ainda montada)
  if (estadoApresentacao.ativa && path !== "/login" && !session.confirmacao) return <Navigate to="/campo/cliente" replace />;

  const vendedor = ehVendedor(me);
  // VU-16: quem usa a rota ou a agenda vê «Mais» em dois grupos; os demais veem a folha de sempre
  const meuDia = can("rotas.visitar") || can("agenda.ver");
  const trocarLoja = async (id: string, nome: string) => {
    setMais(false);
    if (id === me.loja_atual.id && !espera.obter()) return;
    try {
      await trocarComCortina({
        alvo: "loja",
        id,
        nome,
        qc,
        aplicar: async () => {
          const trocou = await session.trocarLoja(id);
          const recusada = sessaoRecusada();
          if (recusada) toast("Sua sessão foi encerrada. Entre novamente para trocar de loja.", "erro");
          else if (!trocou) toast("Não foi possível trocar de loja.", "erro");
          return trocou && !recusada;
        },
        recarregar: () => recarregarLoja(qc),
        // no celular quem abriu a troca foi o Menu, o último lugar da barra
        retorno: () => document.querySelector<HTMLElement>(celular ? ".cs-base .cel-lugar:last-child" : '[data-testid="campo-mais"]'),
        semCortina: () => toast(`Loja alterada para ${nome}`),
      });
    } catch (e) {
      toast(msgErroLocal(e, "Não foi possível trocar de loja."), "erro"); // ROB-06: servidor indisponível
    }
  };
  const ativo = (p: string) => path === p;
  // telas abertas pela folha «Mais» acendem «Mais» na barra (quem só entrega tem a aba «Entregas» própria)
  const noMais = ["/campo/hoje", "/campo/rota", "/campo/execucao", "/campo/entregas", "/campo/oportunidades", "/campo/metas", "/campo/contagem", "/campo/prospeccao", "/campo/precos"].some((p) => ativo(p) || path.startsWith(`${p}/`)) && !(soEntrega && path.startsWith("/campo/entregas"));
  const resumo = carrinho.carregado && carrinho.itens > 0;
  // CEL-05: no celular, o pedido e a revisão são telas de tarefa (topo e rodapé próprios); no catálogo com itens, o rodapé do
  // pedido toma o lugar da barra
  const tarefa = celular && (path === "/campo/pedido" || path === "/campo/revisar");
  const semBarra = tarefa || (celular && path === "/campo" && resumo);
  const podeConversar = !soEntrega && can("ia.usar") && can("vendas.orcamentos.criar");
  const avisarFalhaAtualizar = (e: unknown) => toast(msgFalhaAtualizar(e), "erro");
  const atualizar = async () => {
    if (sessaoRecusada()) return toast("Sua sessão foi encerrada. Entre novamente para atualizar.", "erro");
    if (!rede.online) {
      toast(`Sem conexão: usando o catálogo${rede.ultimaSync ? ` de ${horaDe(rede.ultimaSync)}` : " salvo no aparelho"}`);
      if (fila.total > 0) setSinc(true);
      return;
    }
    if (fila.total > 0 && escopo) {
      setSinc(true);
      // ROB-102: quem tocou em «Atualizar» com a fila cheia vê o motivo se o catálogo falhou (a fila não sobe nesta volta); a folha da fila já está aberta
      void motor.sincronizarAgora().catch((e) => avisarFalhaAtualizar(e));
      return;
    }
    try {
      await motor.sincronizarAgora();
      await qc.invalidateQueries({ queryKey: ["campo"] });
      toast("Catálogo atualizado");
    } catch (e) {
      avisarFalhaAtualizar(e);
    }
  };

  const statusBtn = (
    <button type="button" className={`cp-ib ${rede.sincronizando ? "gira" : ""}`} aria-label={rede.online ? "Atualizar catálogo" : "Sem conexão"} onClick={() => void atualizar()} data-testid="campo-atualizar" data-rede={!rede.online ? "offline" : rede.sincronizando ? "sincronizando" : "online"}>
      {rede.online ? <ArrowsClockwise className="ic" /> : <WifiSlash className="ic" />}
      <span className={`cp-pdot ${rede.online && fila.decisoes === 0 ? "" : "w"}`} aria-hidden="true" />
      {fila.total > 0 && <span className="cp-bdg num" data-testid="campo-fila-contador">{fila.total}</span>}
    </button>
  );

  // as funções que não são do dia, na ordem de sempre
  const outras = [
    can("estoque.contagens.contar") && { to: "/campo/contagem" as const, testid: "campo-contagem", Icone: Barcode, rotulo: "Contagem de estoque" },
    can("prospeccao.ver") && { to: "/campo/prospeccao" as const, testid: undefined, Icone: MapPin, rotulo: "Prospecção" },
    can("precos.concorrentes.ver") && { to: "/campo/precos" as const, testid: "campo-precos-link", Icone: Tag, rotulo: "Preços dos concorrentes" },
    podeEntregar(me) && !soEntrega && { to: "/campo/entregas" as const, testid: "campo-mais-entregas", Icone: Truck, rotulo: "Entregas" },
    !soEntrega && { to: "/campo/cliente" as const, testid: "campo-ao-cliente", Icone: Presentation, rotulo: "Catálogo para o cliente" },
    !me.so_campo && !vendedor && { to: "/" as const, testid: "campo-voltar-erp", Icone: ArrowUUpLeft, rotulo: "Voltar ao ERP" },
  ].filter((o) => !!o);
  const quem = (
    <div className="cp-mais-quem">
      <span className="avatar">{(me.nome ?? "?").split(" ").map((p) => p[0]).slice(0, 2).join("").toUpperCase()}</span>
      <div><b>{me.nome}</b><small>{me.loja_atual.nome}</small></div>
    </div>
  );
  const seletorTema = (
    <span className="seg">
      <button type="button" aria-pressed={tema === "light"} aria-label="Tema claro" onClick={() => (setTema("light"), gravarTema("light"))}><Sun className="ic" /></button>
      <button type="button" aria-pressed={tema === "dark"} aria-label="Tema escuro" onClick={() => (setTema("dark"), gravarTema("dark"))}><Moon className="ic" /></button>
    </span>
  );
  const lojas = me.lojas.length > 1 && (
    <div className="cp-mais-lojas" role="group" aria-label="Loja">
      {me.lojas.map((l) => (
        <button type="button" key={l.id} className="cp-mais-it" onClick={() => void trocarLoja(l.id, l.nome)}>
          <Storefront className="ic" />{l.nome}{l.id === me.loja_atual.id && <Check className="ic cp-ok" />}
        </button>
      ))}
    </div>
  );
  const sairBotao = (
    <button type="button" className="btn ghost cp-sair" onClick={() => void sair()}>
      <SignOut className="ic" />Sair
    </button>
  );

  return (
    <div className={`campo ${duasColunas ? "cp-duas" : ""} ${semBarra ? "cel-fluxo" : ""}`} data-testid="campo">
      {!tarefa && <header className="cp-top">
        {semBarra ? (
          // CEL-05: com itens no carrinho não há barra de baixo; a saída é esta, e o pedido fica salvo no aparelho
          <button type="button" className="cp-ib" aria-label="Voltar" onClick={sairDoFluxo} data-testid="campo-voltar"><ArrowLeft className="ic" aria-hidden="true" /></button>
        ) : (
          <span className="mark" aria-hidden="true">n</span>
        )}
        <div className="cp-tt">
          <h1>{TITULOS[path] ?? (path.startsWith("/campo/entregas/") ? "Entregas" : path.startsWith("/campo/prospeccao/") ? "Prospecção" : path.startsWith("/campo/execucao/") ? "Execução" : path.startsWith("/campo/precos/") ? "Preços dos concorrentes" : celular ? "Vendas" : "Modo vendedor")}</h1>
          {rede.online ? (
            <small aria-busy={ocupado}>{ocupado ? <span className="spinner" aria-hidden /> : <Storefront className="ic" />}{celular ? <span className="cp-tt-nome">{me.loja_atual.nome}</span> : me.loja_atual.nome}</small>
          ) : (
            <small data-testid="campo-sem-sinal"><WifiSlash className="ic" />Sem conexão{rede.ultimaSync ? ` · ${horaDe(rede.ultimaSync)}` : ""}</small>
          )}
        </div>
        <div className="cp-acoes">
          {path !== "/campo" && statusBtn}
          {celular && path === "/campo/hoje" && !me.so_campo && (
            <>
              <button type="button" className="cp-ib" aria-label="Busca global" onClick={() => setBusca(true)} data-testid="busca-global"><MagnifyingGlass className="ic" /></button>
              <Sino aoAbrir={() => setAssist(null)} />
            </>
          )}
        </div>
        {path === "/campo" && (
          <div className="cp-acoes">
            {can("relatorios.custos.ver") && !semBarra && (
              <button type="button" className="cp-ib" aria-label="Calculadora" onClick={() => setCalc(true)} data-testid="campo-calculadora"><CalcIcon className="ic" /></button>
            )}
            <button type="button" className="cp-ib" aria-label="Ler código" onClick={() => setLeitor(true)} data-testid="campo-leitor"><Barcode className="ic" /></button>
            {statusBtn}
            {celular && podeConversar && (
              <button type="button" className="cp-ib" onClick={() => setAssist({ gravar: true })} aria-label="Falar com o Assistente" aria-haspopup="dialog" data-testid="campo-mic"><Microphone className="ic" /></button>
            )}
            {celular ? (
              <button type="button" className={`cp-ib ${resumo ? "cp-com-itens" : ""}`} aria-label={`Itens do pedido: ${carrinho.itens}`} aria-haspopup="dialog" onClick={abrirItens} data-testid="campo-topo-pedido">
                <ShoppingCart className="ic" weight={resumo ? "fill" : "regular"} />
                {resumo && <span className="cp-bdg num" key={carrinho.itens}>{carrinho.itens}</span>}
              </button>
            ) : !duasColunas && <Link to="/campo/pedido" className="cp-ib" aria-label={`Pedido${carrinho.itens ? `, ${carrinho.itens} ${carrinho.itens === 1 ? "item" : "itens"}` : ""}`} data-testid="campo-topo-pedido">
              <ShoppingCart className="ic" />
              {carrinho.carregado && carrinho.itens > 0 && <span className="cp-bdg num">{carrinho.itens}</span>}
            </Link>}
          </div>
        )}
      </header>}
      {semArmazem && !soContagem && (
        <div className="cp-strip w" role="status" data-testid="campo-sem-armazem">
          <Warning className="ic" />
          <span>Este aparelho não salva dados: o pedido só é registrado com conexão.</span>
        </div>
      )}
      {sessaoEncerrada && faixaSessao("Os pedidos salvos neste aparelho são mantidos e, quando o mesmo usuário entrar, são enviados ou retornam para conferência.")}
      {!sessaoEncerrada && escopo && !soContagem && <FaixaSincronia e={escopo} onAbrir={() => setSinc(true)} testid={path === "/campo/rascunhos" ? "campo-offline-aviso" : undefined} />}
      <TrocaEspera />
      <main className="cp-col">
        {/* CD-46: nunca por cima de um pedido em andamento */}
        {carrinho.carregado && carrinho.itens === 0 && path !== "/campo/pedido" && path !== "/campo/revisar" && <Suspense fallback={null}><TermosDeUso /></Suspense>}
        <AbrirFilaDoCampo.Provider value={() => setSinc(true)}>
          <Outlet key={zerada} />
        </AbrirFilaDoCampo.Provider>
      </main>
      {soContagem && !celular && (
        <div className="cp-col cp-so-contagem">
          <button type="button" className="btn ghost cp-sair" onClick={() => void sair()}><SignOut className="ic" />Sair</button>
        </div>
      )}
      {duasColunas && (
        <aside className="cp-painel" aria-label="Pedido em andamento" data-testid="campo-painel-pedido">
          <Suspense fallback={<div className="cp-centro"><Spinner /></div>}>
            <PainelPedido painel />
          </Suspense>
        </aside>
      )}

      {celular && !semBarra && (
        <Suspense fallback={null}>
          <CascaCelular
            topo={false}
            selos={{ pedidos: fila.total }}
            onBusca={me.so_campo ? undefined : () => setBusca(true)}
            onAssistente={podeConversar ? () => setAssist({}) : undefined}
            onSair={() => void sair()}
            tema={tema}
            onTema={(t) => (setTema(t), gravarTema(t))}
            onLoja={(id, nome) => void trocarLoja(id, nome)}
            atualizacao={soContagem ? undefined : { resumo: !rede.online ? "Sem conexão" : rede.ultimaSync ? `Às ${horaDe(rede.ultimaSync)}` : "", aoTocar: () => void atualizar() }}
            menuExtra={<NotaIOS />}
            acima={
              resumo && !soEntrega && !soContagem && path !== "/campo/pedido" && path !== "/campo/revisar" ? (
                <Link to="/campo/pedido" className="cs-pedido" aria-label="Pedido em andamento" data-testid="campo-barra-pedido">
                  <span className="cs-pedido-texto">
                    <b className="num" data-testid="campo-barra-total">{brl(carrinho.totalFinal).replace("\u00a0", " ")}</b>
                    <span data-testid="campo-barra-itens">{carrinho.parado ? "Pedido sem alterações · " : ""}{carrinho.itens} {carrinho.itens === 1 ? "item" : "itens"} · {virgula(String(carrinho.unidades))} un</span>
                  </span>
                  <span className="btn primary">Ver pedido</span>
                </Link>
              ) : undefined
            }
          />
        </Suspense>
      )}
      {busca && <Suspense fallback={null}><CommandPalette open onClose={() => setBusca(false)} /></Suspense>}

      {!soContagem && !celular && <nav className="cp-fbar" aria-label="Modo vendedor">
        <IndicadorBarra chave={path} seletor=".cp-t.on" className="cp-ind" />
        {soEntrega ? (
          <Link to="/campo/entregas" className={`cp-t ${path.startsWith("/campo/entregas") ? "on" : ""}`} aria-current={path.startsWith("/campo/entregas") ? "page" : undefined} data-testid="campo-aba-entregas">
            <Truck className="ic" weight={path.startsWith("/campo/entregas") ? "fill" : "regular"} />Entregas
          </Link>
        ) : (
          <>
        <Link to="/campo" className={`cp-t ${ativo("/campo") ? "on" : ""}`} aria-current={ativo("/campo") ? "page" : undefined}>
          <Package className="ic" weight={ativo("/campo") ? "fill" : "regular"} />Catálogo
        </Link>
        <Link to="/campo/pedido" className={`cp-tp ${resumo ? "" : "vazio"} ${carrinho.parado ? "parado" : ""}`} aria-current={ativo("/campo/pedido") ? "page" : undefined} data-testid="campo-barra-pedido" aria-label="Pedido em andamento">
          <ShoppingCart className="ic" />
          {resumo ? (
            <span className="cp-l">
              <span data-testid="campo-barra-itens">{carrinho.parado ? "Pedido sem alterações · " : ""}{carrinho.itens} {carrinho.itens === 1 ? "item" : "itens"} · {virgula(String(carrinho.unidades))} un</span>
              {/* espaço comum no lugar do «R$\u00a0»: no trilho do tablet o total quebra em duas linhas em vez de vazar */}
              <b className={`num ${carrinho.totalFinal >= 1e6 ? "cp-milhao" : ""}`} data-testid="campo-barra-total">{brl(carrinho.totalFinal).replace("\u00a0", " ")}</b>
            </span>
          ) : (
            <span className="cp-l"><b>Novo pedido</b></span>
          )}
        </Link>
        {podeConversar && (
          <button type="button" className="cp-mic" onClick={() => setAssist({ gravar: true })} aria-label="Falar com o Assistente" aria-haspopup="dialog" data-testid="campo-mic">
            <Microphone className="ic" weight="fill" />
          </button>
        )}
        <Link to="/campo/rascunhos" className={`cp-t ${ativo("/campo/rascunhos") ? "on" : ""}`} aria-current={ativo("/campo/rascunhos") ? "page" : undefined}>
          <ClipboardText className="ic" weight={ativo("/campo/rascunhos") ? "fill" : "regular"} />Pedidos
          {fila.total > 0 && <span className={`cp-tab-n num ${rede.online ? "" : "w"}`} data-testid="campo-aba-contador">{fila.total}</span>}
        </Link>
          </>
        )}
        <button type="button" className={`cp-t ${noMais ? "on" : ""}`} aria-haspopup="dialog" onClick={() => setMais(true)} data-testid="campo-mais">
          <DotsThree className="ic" weight="bold" />Mais
        </button>
      </nav>}

      {assist && <Suspense fallback={null}><PainelIA onFechar={() => setAssist(null)} inicial={assist} /></Suspense>}
      {calc && <Calculadora onClose={() => setCalc(false)} />}
      {escopo && (
        <>
          <SincroniaSheet e={escopo} aberto={sinc} onFechar={() => setSinc(false)} onDecidir={(i) => (setSinc(false), setDecidindo(i))} onRevisar={() => void nav({ to: "/campo/rascunhos" })} />
          <ClienteDuplicadoSheet e={escopo} item={decidindo} onFechar={() => setDecidindo(null)} />
        </>
      )}
      <LeitorCodigo
        aberto={leitor}
        onFechar={() => setLeitor(false)}
        onNaoAchou={(codigo) => {
          pedirBusca(codigo);
          void nav({ to: "/campo" });
        }}
      />

      {confirmacao}
      {carrinho.cupom && <Suspense fallback={null}><SincronizaCupom /></Suspense>}
      {celular && itensMontada && <Suspense fallback={null}><ItensFolha aberta={itens} onFechar={fecharItens} /></Suspense>}
      {!celular && <Sheet open={mais} onClose={() => setMais(false)} title="Mais">
        {meuDia ? (
          <div className="cp-mais">
            <NotaIOS />
            <h3 className="cp-mais-grupo">Meu dia</h3>
            <Suspense fallback={<div className="cp-centro"><Spinner /></div>}><MaisMeuDia /></Suspense>
            {outras.length > 0 && (
              <>
                <h3 className="cp-mais-grupo">Outras funções</h3>
                <div className="cp-mais-lista">{outras.map((o) => <Link key={o.to} to={o.to} className="cp-mais-linha" data-testid={o.testid}><o.Icone className="ic" /><span>{o.rotulo}</span><CaretRight className="ic cp-mais-seta" aria-hidden="true" /></Link>)}</div>
              </>
            )}
            {lojas}
            <div className="cp-mais-pe">
              {quem}
              {seletorTema}
            </div>
            {sairBotao}
          </div>
        ) : (
          <div className="cp-mais">
            {quem}
            <div className="cp-mais-lin">
              Tema
              {seletorTema}
            </div>
            {lojas}
            <NotaIOS />
            {outras.map((o) => <Link key={o.to} to={o.to} className={`btn ${o.to === "/" ? "cp-voltar" : "cp-ao-cliente"}`} data-testid={o.testid}><o.Icone className="ic" />{o.rotulo}</Link>)}
            {sairBotao}
          </div>
        )}
      </Sheet>}
    </div>
  );
}
