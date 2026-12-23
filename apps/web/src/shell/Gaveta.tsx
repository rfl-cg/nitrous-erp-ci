import { Buildings, CaretDown, ChatCenteredDots, Check, DeviceMobile, Handshake, Laptop, LockKey, Moon, Question, ShieldCheck, SignOut, Storefront, Sparkle, Sun, X } from "@phosphor-icons/react";
import { Link, useRouterState } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { useCan } from "../lib/session";
import { TAMANHOS, type Tamanho } from "../lib/tamanho-tela";
import { PERM_CAMPO } from "./modo-campo";
import { modulos, subVisivel, type Modulo } from "./modules";

type Loja = { id: string; nome: string; cnpj?: string | null };
type Props = {
  aberta: boolean;
  onFechar: () => void;
  /** botão do cabeçalho que abriu a gaveta: recebe o foco de volta ao fechar */
  retorno: React.RefObject<HTMLElement | null>;
  usuario?: { nome?: string; email?: string };
  lojaAtual?: string;
  lojas: Loja[];
  tema: string;
  onTema: (t: "light" | "dark") => void;
  tamanho: { efetivo: Tamanho; definir: (t: Tamanho) => void; cabe: (t: Tamanho) => boolean };
  onLoja: (id: string, nome: string) => void;
  onTrocarSenha: () => void;
  duasEtapas?: boolean;
  onDuasEtapas: () => void;
  onSessoes: () => void;
  onCelular: () => void;
  onIA?: () => void;
  /** «Grupo econômico» (EMP-02): só vem para quem administra o grupo, a mesma regra do menu da conta do computador; sem ele, o item não aparece */
  onGrupo?: () => void;
  /** mesma ação do botão «Ajuda» do cabeçalho do computador */
  onAjuda: () => void;
  onReportar?: () => void;
  onSair: () => void;
};

const FOCAVEL = 'a[href], button:not([disabled]), [tabindex]:not([tabindex="-1"])';
const DISTANCIA_FECHAR = 72;

// Navegar para uma rota ainda carregando esconde o cabeçalho (Suspense) e tira o foco do botão:
// reafirma o foco até ele ficar estável (ou por ~8 s), enquanto ninguém mais o tomou. Devolve o cancelamento.
function devolverFoco(botao: HTMLElement | null): () => void {
  let quadros = 480;
  let estavel = 0;
  let raf = 0;
  const passo = () => {
    const f = document.activeElement;
    const livre = !f || f === document.body || f === botao || !!f?.closest("#gaveta");
    if (!botao || !livre || --quadros <= 0 || estavel >= 30) return; // o foco já foi para outro lugar (campo da página, por exemplo)
    if (f !== botao && botao.offsetParent !== null) botao.focus();
    estavel = document.activeElement === botao ? estavel + 1 : 0;
    raf = requestAnimationFrame(passo);
  };
  passo();
  return () => cancelAnimationFrame(raf);
}

/**
 * Menu lateral do toque (celular e tablet): módulos de `modules.ts` com os submódulos em acordeão,
 * por cima do conteúdo e com fundo escurecido. Só usa transform/opacity.
 */
export default function Gaveta({ aberta, onFechar, retorno, usuario, lojaAtual, lojas, tema, onTema, tamanho, onLoja, onTrocarSenha, duasEtapas, onDuasEtapas, onSessoes, onCelular, onIA, onGrupo, onAjuda, onReportar, onSair }: Props) {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const can = useCan();
  const painel = useRef<HTMLElement>(null);
  const [expandido, setExpandido] = useState<string | null>(null);
  const [lojasAbertas, setLojasAbertas] = useState(false);
  const [arrasto, setArrasto] = useState(0);
  const gesto = useRef<{ x: number; y: number; id: number; ativo: boolean } | null>(null);

  const subsVisiveis = (m: Modulo) => m.subs?.filter((s) => subVisivel(can, s)) ?? [];
  const ativo = (m: Modulo) => (m.to && m.to !== "/" ? path.startsWith(m.to) : m.to === path) || !!m.subs?.some((s) => path.startsWith(s.to));

  // Ao abrir: o módulo atual vem aberto; o foco vai para dentro; ao fechar, volta ao botão do cabeçalho.
  const eraAberta = useRef(false);
  const cancelarFoco = useRef<() => void>(() => {});
  useEffect(() => {
    if (aberta) {
      cancelarFoco.current(); // reaberta antes de o foco voltar ao botão
      eraAberta.current = true;
      setExpandido(modulos.find(ativo)?.id ?? null);
      setLojasAbertas(false);
      setArrasto(0);
      document.documentElement.classList.add("gv-aberta");
      painel.current?.querySelector<HTMLElement>(".gv-x")?.focus();
    } else if (eraAberta.current) {
      eraAberta.current = false;
      document.documentElement.classList.remove("gv-aberta");
      cancelarFoco.current = devolverFoco(retorno.current);
    }
    return () => document.documentElement.classList.remove("gv-aberta");
    // eslint-disable-next-line react-hooks/exhaustive-deps -- reage só ao abrir e fechar; ativo e retorno não podem reabrir a gaveta
  }, [aberta]);

  // Navegar fecha a gaveta.
  const pathAnterior = useRef(path);
  useEffect(() => {
    if (pathAnterior.current !== path) onFechar();
    pathAnterior.current = path;
  }, [path, onFechar]);

  // Esc fecha; Tab fica preso dentro enquanto aberta.
  useEffect(() => {
    if (!aberta) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        onFechar();
        return;
      }
      if (e.key !== "Tab" || !painel.current) return;
      const itens = Array.from(painel.current.querySelectorAll<HTMLElement>(FOCAVEL)).filter((el) => el.offsetParent !== null);
      if (!itens.length) return;
      const primeiro = itens[0];
      const ultimo = itens[itens.length - 1];
      if (!painel.current.contains(document.activeElement)) {
        e.preventDefault();
        primeiro.focus();
      } else if (e.shiftKey && document.activeElement === primeiro) {
        e.preventDefault();
        ultimo.focus();
      } else if (!e.shiftKey && document.activeElement === ultimo) {
        e.preventDefault();
        primeiro.focus();
      }
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [aberta, onFechar]);

  // Arrastar para a esquerda fecha (o painel acompanha o dedo).
  const onDown = (e: React.PointerEvent) => {
    if (e.pointerType === "mouse") return;
    gesto.current = { x: e.clientX, y: e.clientY, id: e.pointerId, ativo: false };
  };
  const onMove = (e: React.PointerEvent) => {
    const g = gesto.current;
    if (!g || g.id !== e.pointerId) return;
    const dx = e.clientX - g.x;
    if (!g.ativo) {
      if (Math.abs(e.clientY - g.y) > 10 && Math.abs(e.clientY - g.y) > Math.abs(dx)) {
        gesto.current = null; // rolagem vertical da lista
        return;
      }
      if (dx > -10) return;
      g.ativo = true;
      painel.current?.setPointerCapture(e.pointerId);
    }
    setArrasto(Math.min(0, dx));
  };
  const onUp = (e: React.PointerEvent) => {
    const g = gesto.current;
    if (!g || g.id !== e.pointerId) return;
    gesto.current = null;
    if (g.ativo && e.clientX - g.x < -DISTANCIA_FECHAR) onFechar();
    setArrasto(0);
  };

  const iniciais = (usuario?.nome ?? "?").split(" ").map((p) => p[0]).slice(0, 2).join("").toUpperCase();

  return (
    <div className={`gv-raiz ${aberta ? "aberta" : ""}`}>
      <div className="gv-scrim" data-sem-teclado="o Esc fecha a gaveta" aria-hidden onClick={onFechar} data-testid="gaveta-fundo" />
      <aside
        id="gaveta"
        ref={painel}
        className="gv"
        role="dialog"
        aria-modal="true"
        aria-label="Menu de navegação"
        aria-hidden={!aberta}
        inert={!aberta}
        style={arrasto ? { transform: `translateX(${arrasto}px)`, transition: "none" } : undefined}
        onPointerDown={onDown}
        onPointerMove={onMove}
        onPointerUp={onUp}
        onPointerCancel={onUp}
      >
        <div className="gv-h">
          <div className="brand">
            <div className="mark">n</div>
            <span>nitrous</span>
          </div>
          <button type="button" className="gv-x" aria-label="Fechar menu" onClick={onFechar}>
            <X className="ic" />
          </button>
        </div>
        <nav className="gv-nav" aria-label="Módulos">
          {modulos.map((m) => {
            const Icon = m.icon;
            const subs = subsVisiveis(m);
            // só o submódulo de prefixo mais longo é o atual ("/vendas" não acende junto com "/vendas/vale-compras")
            const subAtual = subs
              .filter((s) => path === s.to || path.startsWith(s.to + "/"))
              .reduce<string | undefined>((melhor, s) => (!melhor || s.to.length > melhor.length ? s.to : melhor), undefined);
            if ((m.subs && !subs.length) || (m.perm && !can(m.perm))) return null;
            const atual = ativo(m);
            const rotulo = (
              <>
                <Icon className="ic" weight={atual ? "fill" : "regular"} />
                <span className="gv-l">{m.label}</span>
                {m.emBreve && <span className="badge-soon">em breve</span>}
              </>
            );
            if (!m.subs) {
              return (
                <Link key={m.id} to={m.to!} className={`gv-it ${atual ? "on" : ""}`} aria-current={atual ? "page" : undefined} onClick={onFechar}>
                  {rotulo}
                </Link>
              );
            }
            const aberto = expandido === m.id;
            return (
              <div key={m.id} className="gv-mod">
                <button type="button" className={`gv-it ${atual ? "on" : ""}`} aria-expanded={aberto} aria-controls={`gv-subs-${m.id}`} onClick={() => setExpandido(aberto ? null : m.id)}>
                  {rotulo}
                  <CaretDown className="ic gv-seta" />
                </button>
                <div id={`gv-subs-${m.id}`} className="gv-subs" hidden={!aberto}>
                  {subs.map((s) => (
                    <Link key={s.to + s.label} to={s.to} activeOptions={{ exact: true }} className={`gv-sub ${s.to === subAtual ? "on" : ""}`} aria-current={s.to === subAtual ? "page" : undefined} onClick={onFechar}>
                      <span>{s.label}</span>
                      {s.emBreve && <span className="badge-soon">em breve</span>}
                    </Link>
                  ))}
                </div>
              </div>
            );
          })}
        </nav>
        <div className="gv-f">
          {can(PERM_CAMPO) && (
            <Link to="/campo" className="gv-it" onClick={onFechar} data-testid="gaveta-modo-vendedor">
              <Handshake className="ic" />
              <span className="gv-l">Modo vendedor</span>
            </Link>
          )}
          <div className="gv-user">
            <span className="avatar">{iniciais}</span>
            <div>
              {usuario?.nome}
              <small>{usuario?.email}</small>
            </div>
          </div>
          <button type="button" className="gv-it" aria-expanded={lojasAbertas} aria-controls="gv-lojas" onClick={() => setLojasAbertas((v) => !v)}>
            <Storefront className="ic" />
            <span className="gv-l">{lojaAtual ?? "…"}</span>
            {lojas.length > 1 && <CaretDown className="ic gv-seta" />}
          </button>
          <div id="gv-lojas" className="gv-subs" hidden={!lojasAbertas || lojas.length < 2}>
            {lojas.map((l) => (
              <button type="button" key={l.id} className={`gv-sub ${l.nome === lojaAtual ? "on" : ""}`} onClick={() => onLoja(l.id, l.nome)}>
                <span>{l.nome}</span>
                {l.nome === lojaAtual && <Check className="ic" />}
              </button>
            ))}
          </div>
          <div className="gv-it gv-tema">
            <span className="gv-l">Tema</span>
            <span className="seg">
              <button type="button" aria-pressed={tema !== "dark"} aria-label="Tema claro" onClick={() => onTema("light")}>
                <Sun className="ic" />
              </button>
              <button type="button" aria-pressed={tema === "dark"} aria-label="Tema escuro" onClick={() => onTema("dark")}>
                <Moon className="ic" />
              </button>
            </span>
          </div>
          <div className="gv-it gv-tema">
            <label className="gv-l" htmlFor="gv-tamanho">Tamanho da tela</label>
            <select id="gv-tamanho" className="tamanho-sel" data-testid="gaveta-tamanho-tela" value={tamanho.efetivo} onChange={(e) => tamanho.definir(Number(e.target.value) as Tamanho)}>
              {TAMANHOS.map((t) => <option key={t} value={t} disabled={!tamanho.cabe(t)}>{t}%{t === 100 ? " (padrão)" : ""}</option>)}
            </select>
          </div>
          <button type="button" className="gv-it" onClick={onTrocarSenha} data-testid="gaveta-trocar-senha">
            <LockKey className="ic" />
            <span className="gv-l">Trocar senha</span>
          </button>
          <button type="button" className="gv-it" onClick={onDuasEtapas} data-testid="gaveta-duas-etapas">
            <ShieldCheck className="ic" />
            <span className="gv-l">Verificação em duas etapas</span>
            <span className={`dfa-pill ${duasEtapas ? "ok" : ""}`}>{duasEtapas ? "Ligada" : "Desligada"}</span>
          </button>
          <button type="button" className="gv-it" onClick={onSessoes} data-testid="gaveta-sessoes">
            <Laptop className="ic" />
            <span className="gv-l">Aparelhos e sessões</span>
          </button>
          <button type="button" className="gv-it" onClick={onCelular} data-testid="gaveta-celular">
            <DeviceMobile className="ic" />
            <span className="gv-l">Celular e códigos</span>
          </button>
          {onIA && (
            <button type="button" className="gv-it" onClick={onIA} data-testid="gaveta-minha-ia">
              <Sparkle className="ic" />
              <span className="gv-l">IA: uso e histórico</span>
            </button>
          )}
          {onGrupo && (
            <button type="button" className="gv-it" onClick={onGrupo} data-testid="gaveta-grupo-economico">
              <Buildings className="ic" />
              <span className="gv-l">Grupo econômico</span>
            </button>
          )}
          <button type="button" className="gv-it" onClick={onAjuda} data-testid="gaveta-ajuda">
            <Question className="ic" />
            <span className="gv-l">Ajuda</span>
          </button>
          {onReportar && <button type="button" className="gv-it" onClick={onReportar}>
            <ChatCenteredDots className="ic" />
            <span className="gv-l">Reportar problema</span>
          </button>}
          <button type="button" className="gv-it" onClick={onSair} data-testid="gaveta-sair">
            <SignOut className="ic" />
            <span className="gv-l">Sair</span>
          </button>
        </div>
      </aside>
    </div>
  );
}
