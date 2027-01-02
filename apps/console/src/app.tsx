import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { ApiError, get, msgErro, onSessao, renovar, sair, ServidorIndisponivel, aoNaoEncontrado } from "./api";
import type { Eu } from "./tipos";
import { Icone, ToastProvider } from "./ui";
import { Login } from "./telas/login";
import { Visao } from "./telas/visao";
import { Empresas } from "./telas/empresas";
import { VPSTela } from "./telas/vps";
import { BancoTela } from "./telas/banco";
import { ErrosTela } from "./telas/erros";
import { FiscalTela } from "./telas/fiscal";
import { IATela } from "./telas/ia";
import { PlanosTela } from "./telas/planos";
import { AuditoriaTela } from "./telas/auditoria";
import { FunilTela } from "./telas/funil";
import { UsoTela } from "./telas/uso";
import { CustosTela } from "./telas/custos";
import { SegurancaTela } from "./telas/seguranca";
import { ObrigacoesTela } from "./telas/obrigacoes";
import { IntegracoesTela } from "./telas/integracoes";
import { SuporteTela } from "./telas/suporte";
import { FilasTela } from "./telas/filas";
import { RecursosTela } from "./telas/recursos";
import { ResumoTela } from "./telas/resumo";
import { LGPDTela } from "./telas/lgpd";
import { StatusTela } from "./telas/status";
import { DominioTela } from "./telas/dominio";
import { MelhoriasTela } from "./telas/melhorias";
import { LotesTela } from "./telas/lotes";
import { GitHubTela } from "./telas/github";
import { IssuesTela } from "./telas/issues";
import { AtualizacoesTela } from "./telas/atualizacoes";
import { LogsTela } from "./telas/logs";
import { IdeiasTela } from "./telas/ideias";
import { CuponsTela } from "./telas/cupons";
import { AssinaturasTela } from "./telas/assinaturas";
import { WhatsAppTela } from "./telas/whatsapp";
import { TermosTela } from "./telas/termos";
import { PasskeysTela } from "./telas/passkeys";
import { SaudeTela } from "./telas/saude";
import { ImplantacaoTela } from "./telas/implantacao";
import { VendasTela } from "./telas/vendas";
import { Sino } from "./sino";
import { AcessoCtx, acessoDe, PAPEIS } from "./acesso";
import { EquipeTela } from "./telas/equipe";

type Rota = "visao" | "empresas" | "saude" | "implantacao" | "vendas" | "vps" | "banco" | "erros" | "fiscal" | "ia" | "whatsapp" | "assinaturas" | "planos" | "funil" | "uso" | "custos" | "seguranca" | "integracoes" | "suporte" | "filas" | "recursos" | "resumo" | "lgpd" | "melhorias" | "lotes" | "github" | "issues" | "atualizacoes" | "logs" | "ideias" | "cupons" | "obrigacoes" | "termos" | "status" | "dominio" | "passkeys" | "equipe" | "auditoria";
// Menu por assunto (M71): a ordem desta lista é a ordem dos grupos e das telas no menu.
const ROTAS: { id: Rota; nome: string; icone: string; grupo: string }[] = [
  { id: "visao", nome: "Visão geral", icone: "home", grupo: "Início" },
  { id: "lotes", nome: "Lotes e publicações", icone: "layers", grupo: "Desenvolvimento" },
  { id: "github", nome: "GitHub", icone: "plug", grupo: "Desenvolvimento" },
  { id: "issues", nome: "Issues do GitHub", icone: "check", grupo: "Desenvolvimento" },
  { id: "atualizacoes", nome: "Atualizações", icone: "refresh", grupo: "Desenvolvimento" },
  { id: "ideias", nome: "Ideias e novas funções", icone: "ai", grupo: "Desenvolvimento" },
  { id: "melhorias", nome: "Melhorias", icone: "flag", grupo: "Desenvolvimento" },
  { id: "recursos", nome: "Recursos em teste", icone: "flag", grupo: "Desenvolvimento" },
  { id: "vps", nome: "VPS e serviços", icone: "srv", grupo: "Servidor" },
  { id: "erros", nome: "Erros e desempenho", icone: "bug", grupo: "Servidor" },
  { id: "logs", nome: "Central de registros", icone: "clock", grupo: "Servidor" },
  { id: "banco", nome: "Banco e backups", icone: "db", grupo: "Servidor" },
  { id: "filas", nome: "Filas e tarefas", icone: "refresh", grupo: "Servidor" },
  { id: "integracoes", nome: "Integrações", icone: "plug", grupo: "Servidor" },
  { id: "status", nome: "Página de status", icone: "chart", grupo: "Servidor" },
  { id: "dominio", nome: "Domínio e certificados", icone: "lock", grupo: "Servidor" },
  { id: "assinaturas", nome: "Assinaturas e pagamentos", icone: "money", grupo: "Financeiro" },
  { id: "planos", nome: "Planos", icone: "bld", grupo: "Financeiro" },
  { id: "cupons", nome: "Cupons", icone: "money", grupo: "Financeiro" },
  { id: "custos", nome: "Custos e margem", icone: "money", grupo: "Financeiro" },
  { id: "obrigacoes", nome: "Agenda de obrigações", icone: "clock", grupo: "Financeiro" },
  { id: "whatsapp", nome: "WhatsApp", icone: "chat", grupo: "Comunicação" },
  { id: "resumo", nome: "Alertas e resumo diário", icone: "mail", grupo: "Comunicação" },
  { id: "empresas", nome: "Empresas", icone: "bld", grupo: "Clientes" },
  { id: "saude", nome: "Saúde dos clientes", icone: "pulse", grupo: "Clientes" },
  { id: "implantacao", nome: "Implantação das empresas", icone: "check", grupo: "Clientes" },
  { id: "vendas", nome: "Vendas do Nitrous", icone: "money", grupo: "Clientes" },
  { id: "suporte", nome: "Suporte e avisos", icone: "chat", grupo: "Clientes" },
  { id: "uso", nome: "Uso do produto", icone: "chart", grupo: "Clientes" },
  { id: "termos", nome: "Termos e privacidade", icone: "doc", grupo: "Clientes" },
  { id: "funil", nome: "Funil de cadastro", icone: "layers", grupo: "Clientes" },
  { id: "fiscal", nome: "Fiscal", icone: "doc", grupo: "Clientes" },
  { id: "ia", nome: "IA e mensagens", icone: "ai", grupo: "IA e segurança" },
  { id: "seguranca", nome: "Segurança", icone: "shield", grupo: "IA e segurança" },
  { id: "lgpd", nome: "LGPD e dados", icone: "lock", grupo: "IA e segurança" },
  { id: "passkeys", nome: "Passkeys", icone: "key", grupo: "IA e segurança" },
  { id: "equipe", nome: "Equipe do console", icone: "bld", grupo: "IA e segurança" },
  { id: "auditoria", nome: "Registro de auditoria", icone: "eye", grupo: "IA e segurança" },
];
const rotaDoHash = (): Rota => {
  const h = location.hash.replace(/^#\/?/, "").split("?")[0] as Rota;
  return ROTAS.some((r) => r.id === h) ? h : "visao";
};

type Estado = { fase: "carregando" } | { fase: "login"; aviso?: string; tentar?: boolean } | { fase: "semAcesso" } | { fase: "ok"; eu: Eu };

export function App() {
  const [estado, setEstado] = useState<Estado>({ fase: "carregando" });

  const conferir = useCallback(async (renovando: boolean) => {
    try {
      if (renovando && !(await renovar())) return setEstado({ fase: "login" });
      const eu = await get<Eu>("/plataforma/eu");
      setEstado({ fase: "ok", eu });
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) {
        await sair();
        return setEstado({ fase: "semAcesso" });
      }
      if (e instanceof ApiError && e.codigo === "duas-etapas-necessaria") {
        await sair();
        return setEstado({ fase: "login", aviso: msgErro(e, "") });
      }
      // servidor fora na abertura (ROB-45): a tela de entrada diz o motivo; o cookie de sessão continua e «Tentar de novo» retoma (ROB-46)
      const fora = (e instanceof ApiError && e.status !== 401) || e instanceof ServidorIndisponivel;
      setEstado({ fase: "login", aviso: fora ? msgErro(e, "") : undefined, tentar: fora || undefined });
    }
  }, []);

  useEffect(() => {
    void conferir(true);
  }, [conferir]);

  // CD-44: 404 no meio do uso da equipe pode ser papel alterado ou acesso removido: relê o /eu e troca o menu
  const daEquipe = estado.fase === "ok" && !!estado.eu.papel && estado.eu.papel !== "dono";
  useEffect(() => (daEquipe ? aoNaoEncontrado(() => void conferir(false)) : undefined), [daEquipe, conferir]);

  // a sessão caiu no meio do uso (token recusado e sem renovação) ou chegou a hora de expirar
  useEffect(() => {
    const sair = onSessao(() => setEstado((e) => (e.fase === "ok" ? { fase: "login", aviso: "Sua sessão expirou. Entre novamente." } : e)));
    return () => void sair();
  }, []);
  useEffect(() => {
    if (estado.fase !== "ok") return;
    const falta = new Date(estado.eu.sessao_expira_em).getTime() - Date.now();
    const t = setTimeout(() => {
      void sair();
      setEstado({ fase: "login", aviso: "Sua sessão no console expirou. Entre novamente." });
    }, Math.max(1000, Math.min(falta, 2 ** 31 - 1)));
    return () => clearTimeout(t);
  }, [estado]);

  if (estado.fase === "carregando") return <div className="center-screen" aria-busy="true"><span className="muted">Carregando…</span></div>;
  if (estado.fase === "semAcesso")
    return (
      <div className="center-screen">
        <div className="login-card">
          <h1>Sem acesso</h1>
          <p className="t2">Sua conta não tem acesso a este console. Solicite a liberação ao administrador da plataforma.</p>
          <button className="btn primary wide" onClick={() => setEstado({ fase: "login" })}>
            Entrar com outra conta
          </button>
        </div>
      </div>
    );
  if (estado.fase === "login")
    return (
      <Login
        key={estado.aviso ?? ""}
        aviso={estado.aviso}
        aoEntrar={() => void conferir(false)}
        aoTentar={estado.tentar ? () => { setEstado({ fase: "carregando" }); void conferir(true); } : undefined}
      />
    );
  return (
    <ToastProvider>
      <Casca eu={estado.eu} aoSair={async () => { await sair(); setEstado({ fase: "login" }); }} />
    </ToastProvider>
  );
}

function Casca({ eu, aoSair }: { eu: Eu; aoSair: () => void }) {
  // CD-44: a pessoa da equipe vê o mesmo menu, só com as telas do papel dela; endereço de outra tela abre a primeira das suas
  const acesso = useMemo(() => acessoDe(eu), [eu]);
  const rotas = useMemo(() => ROTAS.filter((r) => acesso.ve(r.id)), [acesso]);
  const [pedida, setRota] = useState<Rota>(rotaDoHash);
  const rota = rotas.some((r) => r.id === pedida) ? pedida : rotas[0]?.id;
  const [menu, setMenu] = useState(false);
  const [tema, setTema] = useState(() => document.documentElement.dataset.theme ?? "light");
  const [badge, setBadge] = useState(0);
  const main = useRef<HTMLElement>(null);
  const topo = useRef<HTMLElement>(null);
  const nav = useRef<HTMLElement>(null);

  useEffect(() => {
    const f = () => { setRota(rotaDoHash()); setMenu(false); };
    window.addEventListener("hashchange", f);
    return () => window.removeEventListener("hashchange", f);
  }, []);
  useEffect(() => {
    const nome = ROTAS.find((r) => r.id === rota)?.nome ?? "";
    document.title = `${nome} · Nitrous Plataforma`;
    main.current?.focus({ preventScroll: true });
    window.scrollTo(0, 0);
  }, [rota]);
  useEffect(() => {
    if (!menu) return;
    const esc = (e: KeyboardEvent) => e.key === "Escape" && setMenu(false);
    document.addEventListener("keydown", esc);
    return () => document.removeEventListener("keydown", esc);
  }, [menu]);

  // A barra do topo cresce com o texto ampliado; a gaveta e o menu fixo começam logo abaixo dela.
  useEffect(() => {
    const el = topo.current;
    if (!el) return;
    const o = new ResizeObserver(() => document.documentElement.style.setProperty("--topo", `${el.offsetHeight}px`));
    o.observe(el);
    return () => o.disconnect();
  }, []);
  // A tela atual fica à vista no menu (ao abrir a gaveta e ao entrar por um endereço), sem rolar a página.
  useEffect(() => {
    const n = nav.current;
    const a = n?.querySelector<HTMLElement>('[aria-current="page"]');
    if (!n || !a) return;
    if (a.offsetTop < n.scrollTop || a.offsetTop + a.offsetHeight > n.scrollTop + n.clientHeight) n.scrollTop = a.offsetTop - (n.clientHeight - a.offsetHeight) / 2;
  }, [menu, rota]);

  const trocarTema = () => {
    const t = tema === "dark" ? "light" : "dark";
    document.documentElement.dataset.theme = t;
    try { localStorage.setItem("console:tema", t); } catch { /* sem armazenamento: vale só nesta aba */ }
    setTema(t);
  };
  const iniciais = (eu.nome || eu.email).split(/\s+/).map((p) => p[0]).slice(0, 2).join("").toUpperCase();
  const emConsole = location.hostname.startsWith("console.");
  const grupos = [...new Set(rotas.map((r) => r.grupo))];

  let tela: ReactNode;
  switch (rota) {
    case "empresas": tela = <Empresas />; break;
    case "saude": tela = <SaudeTela />; break;
    case "implantacao": tela = <ImplantacaoTela />; break;
    case "vendas": tela = <VendasTela />; break;
    case "vps": tela = <VPSTela />; break;
    case "banco": tela = <BancoTela />; break;
    case "erros": tela = <ErrosTela />; break;
    case "fiscal": tela = <FiscalTela />; break;
    case "ia": tela = <IATela />; break;
    case "whatsapp": tela = <WhatsAppTela />; break;
    case "funil": tela = <FunilTela />; break;
    case "uso": tela = <UsoTela />; break;
    case "custos": tela = <CustosTela />; break;
    case "seguranca": tela = <SegurancaTela />; break;
    case "obrigacoes": tela = <ObrigacoesTela />; break;
    case "termos": tela = <TermosTela />; break;
    case "integracoes": tela = <IntegracoesTela />; break;
    case "suporte": tela = <SuporteTela />; break;
    case "filas": tela = <FilasTela />; break;
    case "recursos": tela = <RecursosTela />; break;
    case "resumo": tela = <ResumoTela />; break;
    case "status": tela = <StatusTela />; break;
    case "dominio": tela = <DominioTela />; break;
    case "lgpd": tela = <LGPDTela />; break;
    case "assinaturas": tela = <AssinaturasTela />; break;
    case "planos": tela = <PlanosTela />; break;
    case "melhorias": tela = <MelhoriasTela />; break;
    case "lotes": tela = <LotesTela />; break;
    case "github": tela = <GitHubTela />; break;
    case "issues": tela = <IssuesTela />; break;
    case "atualizacoes": tela = <AtualizacoesTela />; break;
    case "logs": tela = <LogsTela />; break;
    case "ideias": tela = <IdeiasTela />; break;
    case "cupons": tela = <CuponsTela />; break;
    case "passkeys": tela = <PasskeysTela />; break;
    case "equipe": tela = <EquipeTela nomeDaTela={(id) => ROTAS.find((r) => r.id === id)?.nome} />; break;
    case "auditoria": tela = <AuditoriaTela />; break;
    case "visao": tela = <Visao aoContarAlertas={setBadge} />; break;
    default: tela = <p className="note">Nenhuma tela disponível para este acesso.</p>;
  }

  return (
    <AcessoCtx.Provider value={acesso}>
      <a className="skip" href="#conteudo" onClick={(e) => { e.preventDefault(); main.current?.focus(); }}>Ir para o conteúdo</a>
      <header className="top" ref={topo}>
        <button className="icon-btn menu-btn" aria-label="Abrir menu" aria-expanded={menu} onClick={() => setMenu((m) => !m)}>
          <Icone nome="menu" />
        </button>
        <div className="brand">
          <span className="mark" aria-hidden="true">N</span>
          <span>
            Nitrous · Plataforma<small>{acesso.dono ? "Console do dono" : `Equipe · ${PAPEIS[acesso.papel] ?? acesso.papel}`}</small>
          </span>
        </div>
        <span className="env">
          <Icone nome="lock" tam={14} />
          <span className="lg">{location.host}</span>
          <span className="lg">·</span>
          {eu.ambiente === "prod" ? "Produção" : eu.ambiente}
        </span>
        <span className="grow" />
        {emConsole ? <span className="chip ok hide-s">Cloudflare Access ativo</span> : null}
        <div className="top-acoes">
          {acesso.dono ? <Sino /> : null}
          <button className="icon-btn" onClick={trocarTema} aria-label="Alternar tema claro/escuro">
            <Icone nome={tema === "dark" ? "sun" : "moon"} />
          </button>
          <span className="avatar" title={eu.email}>{iniciais}</span>
        </div>
      </header>
      <div className="body">
        <nav className={`nav${menu ? " on" : ""}`} aria-label="Seções do console" ref={nav}>
          {grupos.map((g, i) => (
            <div key={g} role="group" aria-labelledby={`menu-g${i}`}>
              <h2 id={`menu-g${i}`}>{g}</h2>
              {rotas.filter((r) => r.grupo === g).map((r) => (
                <a key={r.id} href={`#${r.id}`} aria-current={rota === r.id ? "page" : undefined}>
                  <Icone nome={r.icone} />
                  {r.nome}
                  {r.id === "visao" && badge > 0 ? <span className="ct" aria-label={`${badge} alertas`}>{badge}</span> : null}
                </a>
              ))}
            </div>
          ))}
          <a href="#sair" onClick={(e) => { e.preventDefault(); aoSair(); }}>
            <Icone nome="out" />
            Sair
          </a>
        </nav>
        <div className={`nav-scrim${menu ? " on" : ""}`} onClick={() => setMenu(false)} aria-hidden="true" />
        <main className="main" id="conteudo" tabIndex={-1} ref={main}>
          {tela}
        </main>
      </div>
    </AcessoCtx.Provider>
  );
}
