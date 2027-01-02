import { msgErroLocal } from "../lib/erro";
import { CaretDown, List, MagnifyingGlass, Question, Sparkle } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { CatchBoundary, Navigate, Outlet, useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useCallback, useEffect, useRef, useState } from "react";
import { filaConfirmacao } from "../lib/confirmacao-reforcada";
import { useArmazem } from "../lib/store-externo";
import { api, session, gereGrupoEconomico, useCan, useMe } from "../lib/session";
import { EVENTO_ASSISTENTE, type PedidoAssistente } from "../assistente-ia/eventos";
import { avisarSeAparelhoSujo, avisoDeSaida } from "../lib/offline/saida";
import { EmailDaPessoa } from "../ui/EmailInput";
import { Popover, useConfirm, useToast } from "../ui/ui";
import { CommandPalette } from "./CommandPalette";
import { Dock, DockOpcoes } from "./Dock";
import { modulos } from "./modules";
import { useTituloDaRota } from "./titulo-rota";
import { ID_CONTEUDO } from "./titulo-rota-regras";
// CEL-01: a casca do celular (alto, barra de baixo, Menu, conta) é um chunk à parte: computador e tablet nunca baixam.
import { CascaCelular } from "../casca-celular-carga";
import { Sino } from "./Sino";
import { useModoUI } from "./modo-ui";
import { AbrirRelato, useRelatosDisponiveis } from "../lib/observabilidade/relato-contexto";
import { useTamanhoTela } from "./tamanho-pref";
import { rotuloNaoLidas, useNovidades } from "../ajuda/useNovidades";
import { aplicarPrefs, lerPrefs, type PrefsAparelho } from "../lib/prefs-aparelho";
import { AUTOMATICO, LARGURA_CELULAR, type Escolha } from "../lib/tamanho-tela";
import { alvoDeTexto, CAMADA_POP, camadaAberta } from "../lib/atalhos";
import { aquecerCortina, espera, recarregarLoja, telaZerada, trocando, trocarComCortina } from "./troca";
import { TrocaEspera } from "./TrocaEspera";
import { MarcaLoja } from "./MarcaLoja";
import { nomesRepetidos } from "./loja-marca-regras";
import { maskCNPJ } from "../lib/format";

// A janela «Trocar senha» é um chunk à parte (A-01: abriu espaço no JS inicial para o Tamanho da tela); baixa assim que a casca monta.
const carregarTrocarSenha = () => import("./TrocarSenha").then((m) => ({ default: m.TrocarSenha }));
const TrocarSenha = lazy(carregarTrocarSenha);

// O conteúdo do menu da conta é um chunk à parte (A-01: abriu espaço no JS inicial para o Tamanho da tela); baixa assim que a casca monta.
const carregarMenuConta = () => import("./MenuConta");
const MenuConta = lazy(carregarMenuConta);
const AvisosPlataforma = lazy(() => import("./AvisosPlataforma"));
const PesquisaNitrous = lazy(() => import("./PesquisaNitrous")); // CD-37: só pede a pesquisa na página inicial
const TermosDeUso = lazy(() => import("./TermosDeUso")); // CD-46: aceite dos termos publicados
const FaixaSemConexao = lazy(() => import("./FaixaSemConexao"));
const AvisoPlano = lazy(() => import("./AvisoPlano").then((m) => ({ default: m.AvisoPlano })));
const AvisoServico = lazy(() => import("./AvisoServico").then((m) => ({ default: m.AvisoServico }))); // SAAS-03
const AvisoFimHorario = lazy(() => import("./AvisoFimHorario").then((m) => ({ default: m.AvisoFimHorario })));

const carregarRelato = () => import("../lib/observabilidade/ReportarProblema");
const ReportarProblema = lazy(carregarRelato);

// A gaveta (menu do toque) é um chunk à parte: o desktop nunca baixa.
const Gaveta = lazy(() => import("./Gaveta"));
// A janela da verificação em duas etapas só carrega quando abre (YT-04).
const DuasEtapasModal = lazy(() => import("./DuasEtapas"));
const ConfirmacaoReforcada = lazy(() => import("./ConfirmacaoReforcada")); // PERM-19: a janela única de ação perigosa
const FaixaEmergencia = lazy(() => import("./FaixaEmergencia")); // PERM-26: acesso de emergência em andamento
const FaixaSuporte = lazy(() => import("./FaixaSuporte")); // CD-17: conta aberta pelo suporte, só leitura
const FaixaDelegacao = lazy(() => import("./FaixaDelegacao")); // PERM-25: atendendo por delegação
const AvisoAparelho = lazy(() => import("./AvisoAparelho")); // PERM-20: aparelho ainda não confiável (só leitura)
const CelularModal = lazy(() => import("./Celular"));
const MinhaIAModal = lazy(() => import("./MinhaIA"));
const SeletorEmpresa = lazy(() => import("./SeletorEmpresa")); // EMP-02: só com 2 ou mais empresas no grupo
// SELETOR-63: a grade da faixa de lojas é um chunk à parte; com mais de uma loja, baixa assim que a casca monta.
const carregarGrade = () => import("./GradeLojas");
const GradeLojas = lazy(carregarGrade);
const GrupoEconomico = lazy(() => import("./GrupoEconomico")); // EMP-02: gestão, só para administradores

// YT-08: a ajuda da tela (gaveta) é um chunk à parte, baixado só na primeira abertura.
const AjudaGaveta = lazy(() => import("../ajuda/AjudaGaveta"));
// IA-01: o painel do Assistente também é um chunk à parte (no JS inicial só entram o botão e o ponto de «há ação esperando»).
const PainelIA = lazy(() => import("../assistente-ia/PainelIA"));


// A-01: tecla física → passo do Tamanho da tela (0 = voltar ao automático)
const TECLAS_TAMANHO: Record<string, 1 | -1 | 0> = { Equal: 1, NumpadAdd: 1, Minus: -1, NumpadSubtract: -1, Digit0: 0, Numpad0: 0 };

type Prefs = PrefsAparelho;

/** @public carregada pelo nome no roteador */
export function Shell() {
  const { data: me } = useMe();
  const anuncioRota = useTituloDaRota(modulos);
  const relatosDisponiveis = useRelatosDisponiveis();
  const [relato, setRelato] = useState<{ erroId?: string }>();
  const abrirRelato = useCallback((erroId?: string) => setRelato({ erroId }), []);
  const reportar = relatosDisponiveis ? abrirRelato : undefined;
  const [cmdk, setCmdk] = useState(false);
  const [ajuda, setAjuda] = useState(false);
  const [assist, setAssist] = useState<PedidoAssistente | null>(null);
  const { naoLidas } = useNovidades(); // CD-37: marca de novidade não lida na Ajuda
  const can = useCan();
  const podeIA = can("ia.usar");
  const podeIARef = useRef(podeIA);
  podeIARef.current = podeIA;
  // Sino, «?» e Assistente são exclusivos: abrir um fecha os outros
  useEffect(() => { if (ajuda) setAssist(null); }, [ajuda]);
  useEffect(() => { if (assist) setAjuda(false); }, [assist]);
  // erro-silencioso: só acende o ponto de propostas pendentes no botão do assistente; sem resposta o botão segue igual, sem ponto
  const uso = useQuery({ queryKey: ["ia-uso"], enabled: podeIA, queryFn: () => api.call(api.client.GET("/ia/uso")), staleTime: 15_000, refetchInterval: 120_000, refetchOnWindowFocus: true, retry: 0 });
  const pendenteIA = (uso.data?.propostas_abertas ?? 0) > 0;
  const [senhaAberta, setSenhaAberta] = useState(false);
  const [senhaMontada, setSenhaMontada] = useState(false);
  useEffect(() => {
    if (senhaAberta) setSenhaMontada(true);
  }, [senhaAberta]);
  useEffect(() => {
    // melhor-esforço: pré-carga do modal de senha; sem rede o pedaço é baixado ao abrir
    void carregarTrocarSenha().catch(() => {});
    // melhor-esforço: pré-carga do menu da conta; sem rede o pedaço é baixado ao abrir
    void carregarMenuConta().catch(() => {});
  }, []);
  const [duasAberta, setDuasAberta] = useState(false);
  const confirmacoes = useArmazem(filaConfirmacao); // PERM-19: pedidos de confirmação de ação perigosa
  const [celularAberto, setCelularAberto] = useState(false);
  const [iaAberta, setIaAberta] = useState(false);
  const [grupoAberto, setGrupoAberto] = useState(false);
  const [prefs, setPrefs] = useState<Prefs>(lerPrefs);
  const modo = useModoUI();
  const toque = modo !== "desktop";
  const celular = modo === "celular";
  const tam = useTamanhoTela();
  const tamRef = useRef(tam);
  tamRef.current = tam;
  const [gaveta, setGaveta] = useState(false);
  const botaoMenu = useRef<HTMLButtonElement>(null);
  const fecharGaveta = useCallback(() => setGaveta(false), []);
  const qc = useQueryClient();
  const nav = useNavigate();
  const toast = useToast();
  const toastRef = useRef(toast);
  toastRef.current = toast;
  const { confirm, node: confirmacao } = useConfirm();
  const ocupado = useArmazem(trocando); // TROCA-LOJA-62
  const zerada = useArmazem(telaZerada); // TROCA-LOJA-63
  const variasLojas = (me?.lojas.length ?? 0) > 1;
  useEffect(() => {
    if (!variasLojas) return;
    aquecerCortina();
    // melhor-esforço: pré-carga da grade de lojas; sem rede o pedaço é baixado ao abrir a faixa
    void carregarGrade().catch(() => {});
  }, [variasLojas]);

  useEffect(() => {
    if (relatosDisponiveis) void carregarRelato().catch(() => {
      // A abertura do diálogo mostra a falha localmente se o chunk não carregar.
    });
  }, [relatosDisponiveis]);

  useEffect(() => {
    aplicarPrefs(prefs);
  }, [prefs]);

  useEffect(() => {
    if (!toque) setGaveta(false);
  }, [toque]);

  // toque: aviso de rolagem lateral nas abas e tabelas (fora do bundle inicial; o computador nunca baixa)
  useEffect(() => {
    if (!toque) return;
    let desligar: (() => void) | undefined;
    let ativo = true;
    void import("./dica-rolagem").then((m) => {
      if (ativo) desligar = m.instalarDicaRolagem();
    });
    return () => {
      ativo = false;
      desligar?.();
    };
  }, [toque]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      // A-01 Tamanho da tela: Alt + / Alt − / Alt 0 (pela tecla física: vale em qualquer layout; AltGr e Ctrl+Alt ficam de fora, são de digitar caracteres)
      const digitando = alvoDeTexto(e);
      // num campo, Option/Alt + tecla digita caractere (macOS: º – ≠): o atalho só vale fora de campos
      // abaixo de 768 px não há tamanho de tela (CEL-01): sem efeito, sem aviso
      if (!digitando && window.innerWidth >= LARGURA_CELULAR && e.altKey && !e.ctrlKey && !e.metaKey && !e.getModifierState("AltGraph")) {
        const d = TECLAS_TAMANHO[e.code];
        if (d !== undefined) {
          e.preventDefault();
          if (e.repeat) return;
          const t = tamRef.current;
          const novo: Escolha = d ? t.passo(d) : AUTOMATICO;
          t.definir(novo);
          toastRef.current(`Tamanho da tela: ${novo === AUTOMATICO ? `automático (${t.automatico}%)` : `${novo}%`}`);
          return;
        }
      }
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setCmdk(true);
        return;
      }
      // Ctrl J abre e fecha o Assistente (só com a permissão; funciona até dentro de um campo)
      if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === "j" && podeIARef.current) {
        e.preventDefault();
        if (!e.repeat) setAssist((a) => (a ? null : {}));
        return;
      }
      // «?» abre e fecha a ajuda; nunca dentro de um campo, com outra tecla de comando ou com um diálogo aberto
      if (e.key === "?" && !e.repeat && !e.ctrlKey && !e.metaKey && !e.altKey && !alvoDeTexto(e) && !camadaAberta(document, CAMADA_POP)) {
        e.preventDefault();
        setAjuda((a) => !a);
      }
    };
    document.addEventListener("keydown", onKey);
    const aoPedirAssistente = (e: Event) => { if (podeIARef.current) setAssist((e as CustomEvent<PedidoAssistente>).detail ?? {}); };
    window.addEventListener(EVENTO_ASSISTENTE, aoPedirAssistente);
    return () => { document.removeEventListener("keydown", onKey); window.removeEventListener(EVENTO_ASSISTENTE, aoPedirAssistente); };
  }, []);

  const abrirSessoes = () => void nav({ to: "/configuracoes/seguranca", search: { aba: "sessoes" } as never });
  const trocarLoja = async (id: string, nome: string) => {
    // com a loja nova sem responder, a tela ainda mostra a anterior: pedir qualquer uma vale
    if (id === me?.loja_atual.id && !espera.obter()) return;
    try {
      await trocarComCortina({ alvo: "loja", id, nome, qc, aplicar: async () => {
        const trocou = await session.trocarLoja(id);
        if (!trocou) toast("Não foi possível trocar de loja.", "erro"); // o servidor não trocou e nada foi lançado
        return trocou;
      }, recarregar: () => recarregarLoja(qc), retorno: () => document.querySelector<HTMLElement>('button[data-testid="loja-atual"]') ?? document.querySelector<HTMLElement>(".cs-base .cel-lugar:last-child"), semCortina: () => toast(`Loja alterada para ${nome}`) });
    } catch (e) {
      toast(msgErroLocal(e, "Não foi possível trocar de loja."), "erro"); // ROB-06: servidor indisponível
    }
  };

  const sair = async () => {
    // sair apaga o que o Modo vendedor guardou neste aparelho: se há pedido não enviado, a pessoa confirma antes
    const aviso = await avisoDeSaida();
    if (aviso && !(await confirm("Sair e excluir os dados deste aparelho?", aviso, "Sair e excluir", true))) return;
    avisarSeAparelhoSujo(await session.logout(), toast); // ROB-103: a saída continua; a pessoa sabe se ficou dado no aparelho
    qc.clear();
    nav({ to: "/login" });
  };

  if (me?.so_campo) return <Navigate to="/campo" replace />;
  // SELETOR-63: a loja atual no centro do topo. O CNPJ aparece embaixo do nome só quando outra loja tem o mesmo nome.
  const loja = me?.loja_atual;
  const cnpjDaLoja = me?.lojas.find((l) => l.id === loja?.id)?.cnpj;
  const rotuloLoja = loja ? (cnpjDaLoja ? `${loja.nome}, CNPJ ${maskCNPJ(cnpjDaLoja)}` : loja.nome) : undefined;
  const cnpjNoTopo = cnpjDaLoja && loja && nomesRepetidos(me.lojas).has(loja.id) ? maskCNPJ(cnpjDaLoja) : "";
  const conteudoDaLoja = (
    <>
      <MarcaLoja loja={loja} alt="Logomarca da empresa" />
      <span className="lj-texto">
        <span className="n">{loja?.nome ?? "…"}</span>
        {cnpjNoTopo && <small>{cnpjNoTopo}</small>}
      </span>
    </>
  );
  return (
    <>
      <a className="pular" href={`#${ID_CONTEUDO}`} onClick={(e) => { e.preventDefault(); const m = document.getElementById(ID_CONTEUDO); m?.focus(); m?.scrollIntoView?.({ block: "start" }); }}>Pular para o conteúdo</a>
      {!celular && <header className="top">
        <div className="top-left">
          {toque && (
            <button ref={botaoMenu} type="button" className="icon-btn menu-btn" aria-label="Abrir menu" title="Abrir menu" aria-expanded={gaveta} aria-controls="gaveta" aria-haspopup="dialog" onClick={() => setGaveta((v) => !v)} data-testid="menu-gaveta">
              <List className="ic" />
            </button>
          )}
          <div className="brand">
            <img className="mark" src="/favicon.svg" alt="Nitrous" width="24" height="24" />
          </div>
          <button className="search" aria-label="Busca global" title="Busca global" onClick={() => setCmdk(true)} data-testid="busca-global">
            <MagnifyingGlass className="ic" />
            <span>Buscar cliente, produto ou ação</span>
            <span className="kbd">Ctrl K</span>
          </button>
        </div>
        {variasLojas ? (
          <Popover
            faixa
            titulo="Trocar de loja"
            trigger={({ toggle, ref, open }) => (
              <button ref={ref} type="button" className="lj-atual" onClick={toggle} aria-haspopup="menu" aria-expanded={open} aria-busy={ocupado} data-testid="loja-atual" title={rotuloLoja} aria-label={rotuloLoja && `Trocar de loja (atual: ${rotuloLoja})`}
                onKeyDown={(e) => {
                  // aberta pelo mouse, o foco fica aqui: a seta para baixo entra na faixa
                  if (!open || e.key !== "ArrowDown") return;
                  e.preventDefault();
                  document.querySelector<HTMLElement>('.pop.faixa.open .lj-tile[tabindex="0"]')?.focus();
                }}>
                {conteudoDaLoja}
                {ocupado ? <span className="spinner" aria-hidden /> : <CaretDown className="ic lj-seta" />}
              </button>
            )}
          >
            {(close) => (
              <div className="lj-faixa">
                <Suspense fallback={<span className="spinner" role="status" aria-label="Carregando" />}>
                  <GradeLojas menu focarFiltro={!toque} lojas={me?.lojas ?? []} atual={loja?.id} onEscolher={(id, nome) => { close(); trocarLoja(id, nome); }} />
                </Suspense>
              </div>
            )}
          </Popover>
        ) : (
          <div className="lj-atual" data-testid="loja-atual" title={rotuloLoja}>{conteudoDaLoja}</div>
        )}
        <div className="top-right">
          {!toque && <DockOpcoes />}
          {(me?.empresas_grupo ?? 0) >= 2 && <Suspense fallback={null}><SeletorEmpresa empresa={me?.empresa} /></Suspense>}
          <Sino aoAbrir={() => { setAssist(null); setAjuda(false); }} />
          {podeIA && (
            <button className="icon-btn ia-btn" aria-label={pendenteIA ? "Assistente, há uma ação aguardando você" : "Assistente"} title="Assistente (Ctrl J)" aria-keyshortcuts="Control+J" aria-pressed={!!assist} onClick={() => setAssist((a) => (a ? null : {}))} data-testid="assistente-ia">
              <Sparkle className="ic" />
              {pendenteIA && <span className="ia-ponto" data-testid="assistente-ia-ponto" aria-hidden />}
            </button>
          )}
          <button className="icon-btn ia-btn" aria-label={naoLidas > 0 ? `Ajuda, novidades: ${rotuloNaoLidas(naoLidas)}` : "Ajuda"} title="Ajuda" aria-keyshortcuts="?" aria-expanded={ajuda} onClick={() => setAjuda((a) => !a)}>
            <Question className="ic" />
            {naoLidas > 0 && <span className="ia-ponto" data-testid="ajuda-ponto" aria-hidden />}
          </button>
          <Popover
            align="right"
            trigger={({ toggle, ref }) => (
              <button ref={ref} className="avatar-btn" aria-label="Sua conta" title="Sua conta" onClick={toggle} data-testid="menu-conta">
                <span className="avatar">{(me?.nome ?? "?").split(" ").map((p) => p[0]).slice(0, 2).join("").toUpperCase()}</span>
              </button>
            )}
          >
            {(fechar) => (
              <Suspense fallback={null}>
                <MenuConta me={me} prefs={prefs} setPrefs={setPrefs} tam={tam} toast={toast} toque={toque} reportar={reportar} fechar={fechar} onSenha={() => setSenhaAberta(true)} onDuasEtapas={() => setDuasAberta(true)} onSessoes={abrirSessoes} onCelular={() => setCelularAberto(true)} onIA={podeIA ? () => setIaAberta(true) : undefined} onGrupo={() => setGrupoAberto(true)} onSair={sair} />
              </Suspense>
            )}
          </Popover>
        </div>
      </header>}
      {celular ? (
        <Suspense fallback={null}>
          <CascaCelular
            onBusca={() => setCmdk(true)}
            onAssistente={podeIA ? () => setAssist((a) => (a ? null : {})) : undefined}
            assistenteAberto={!!assist}
            pendenteIA={pendenteIA}
            onAvisos={() => { setAssist(null); setAjuda(false); }}
            onAjuda={() => setAjuda(true)}
            onReportar={reportar && (() => reportar())}
            onSair={sair}
            tema={prefs.theme ?? "light"}
            onTema={(theme) => setPrefs((p) => ({ ...p, theme }))}
            onLoja={trocarLoja}
            // com o celular deitado (janela de 768 px ou mais) a escolha de tamanho ainda vale
            tamanho={window.innerWidth >= 768 ? tam : undefined}
          />
        </Suspense>
      ) : toque ? (
        <Suspense fallback={null}>
          <Gaveta
            aberta={gaveta}
            onFechar={fecharGaveta}
            retorno={botaoMenu}
            usuario={me}
            lojaAtualId={me?.loja_atual.id}
            lojas={me?.lojas ?? []}
            tema={prefs.theme ?? "light"}
            onTema={(theme) => setPrefs((p) => ({ ...p, theme }))}
            tamanho={tam}
            onLoja={(id, nome) => {
              fecharGaveta();
              trocarLoja(id, nome);
            }}
            onTrocarSenha={() => (fecharGaveta(), setSenhaAberta(true))}
            duasEtapas={me?.duas_etapas}
            onDuasEtapas={() => (fecharGaveta(), setDuasAberta(true))}
            onSessoes={() => (fecharGaveta(), abrirSessoes())}
            onCelular={() => (fecharGaveta(), setCelularAberto(true))}
            onIA={podeIA ? () => (fecharGaveta(), setIaAberta(true)) : undefined}
            onGrupo={gereGrupoEconomico(me) ? () => (fecharGaveta(), setGrupoAberto(true)) : undefined}
            onAjuda={() => (fecharGaveta(), setAjuda(true))}
            onReportar={reportar && (() => (fecharGaveta(), reportar()))}
            onSair={sair}
          />
        </Suspense>
      ) : (
        <Dock />
      )}
      <Suspense fallback={null}><FaixaSemConexao /></Suspense>
      <TrocaEspera />
      <main className="page" id={ID_CONTEUDO} tabIndex={-1}>
        <Suspense fallback={null}><AvisosPlataforma /></Suspense>
        {me && !me.suporte && <Suspense fallback={null}><PesquisaNitrous /></Suspense>}
        <Suspense fallback={null}><TermosDeUso /></Suspense>
        {relato && (
          <CatchBoundary getResetKey={() => relato} errorComponent={() => (
            <div className="relato-nota relato-falha">
              <span role="alert">Não foi possível abrir o formulário de relato.</span>
              <button className="btn" onClick={() => setRelato(undefined)}>Fechar aviso</button>
            </div>
          )}>
            <Suspense fallback={null}>
              <ReportarProblema erroId={relato.erroId} onClose={() => setRelato(undefined)} />
            </Suspense>
          </CatchBoundary>
        )}
        {me?.suporte && <Suspense fallback={null}><FaixaSuporte empresa={me.empresa} /></Suspense>}
        {me?.emergencia_ate && <Suspense fallback={null}><FaixaEmergencia ate={me.emergencia_ate} /></Suspense>}
        {!!me?.delegacoes?.length && <Suspense fallback={null}><FaixaDelegacao delegacoes={me.delegacoes} /></Suspense>}
        <Suspense fallback={null}><AvisoPlano /></Suspense>
        <Suspense fallback={null}><AvisoServico /></Suspense>
        {me?.aparelho_restrito && <Suspense fallback={null}><AvisoAparelho confirmavel={!!me.aparelho_confirmavel} /></Suspense>}
        <AbrirRelato.Provider value={reportar}><EmailDaPessoa.Provider value={me?.email}><Outlet key={zerada} /></EmailDaPessoa.Provider></AbrirRelato.Provider>
      </main>
      <div className="sr-only" role="status" aria-live="polite" data-testid="anuncio-rota">{anuncioRota}</div>
      {ajuda && <Suspense fallback={null}><AjudaGaveta onFechar={() => setAjuda(false)} reportar={reportar} /></Suspense>}
      {assist && podeIA && <Suspense fallback={null}><PainelIA onFechar={() => setAssist(null)} inicial={assist} /></Suspense>}
      <CommandPalette open={cmdk} onClose={() => setCmdk(false)} onReportar={reportar} tamanho={celular ? undefined : tam} />
      {(senhaAberta || senhaMontada) && <Suspense fallback={null}><TrocarSenha open={senhaAberta} onClose={() => setSenhaAberta(false)} /></Suspense>}
      {me?.horario_encerra_em && <Suspense fallback={null}><AvisoFimHorario /></Suspense>}
      {confirmacoes.length > 0 && <Suspense fallback={null}><ConfirmacaoReforcada /></Suspense>}
      {duasAberta && (
        <Suspense fallback={null}>
          <DuasEtapasModal open onClose={() => setDuasAberta(false)} onCelular={() => setCelularAberto(true)} />
        </Suspense>
      )}
      {grupoAberto && (
        <Suspense fallback={null}>
          <GrupoEconomico onClose={() => setGrupoAberto(false)} />
        </Suspense>
      )}
      {celularAberto && (
        <Suspense fallback={null}>
          <CelularModal open onClose={() => setCelularAberto(false)} />
        </Suspense>
      )}
      {iaAberta && (
        <Suspense fallback={null}>
          <MinhaIAModal open onClose={() => setIaAberta(false)} />
        </Suspense>
      )}
      {confirmacao}
    </>
  );
}
