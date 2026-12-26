import { Buildings, CaretDown, ChatCenteredDots, DeviceMobile, Handshake, Laptop, LockKey, Moon, Question, ShieldCheck, SignOut, Sparkle, Sun, X } from "@phosphor-icons/react";
import { Link, useRouterState } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { useCan } from "../lib/session";
import { SeletorTamanho } from "./SeletorTamanho";
import type { TamanhoTela } from "./tamanho-pref";
import { PERM_CAMPO } from "./modo-campo";
import { itemAtivo } from "./menu-regras";
import { gruposVisiveis, modulos, moduloVisivel } from "./modules";
import GradeLojas from "./GradeLojas";
import { MarcaLoja } from "./MarcaLoja";
import { coresDasLojas } from "./loja-marca-regras";

type Loja = { id: string; nome: string; cnpj?: string | null };
type Props = {
  aberta: boolean;
  onFechar: () => void;
  /** botão do cabeçalho que abriu a gaveta: recebe o foco de volta ao fechar */
  retorno: React.RefObject<HTMLElement | null>;
  usuario?: { nome?: string; email?: string; empresa?: string };
  lojaAtualId?: string;
  lojas: Loja[];
  tema: string;
  onTema: (t: "light" | "dark") => void;
  tamanho: TamanhoTela;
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
export default function Gaveta({ aberta, onFechar, retorno, usuario, lojaAtualId, lojas, tema, onTema, tamanho, onLoja, onTrocarSenha, duasEtapas, onDuasEtapas, onSessoes, onCelular, onIA, onGrupo, onAjuda, onReportar, onSair }: Props) {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const search = useRouterState({ select: (s) => s.location.search as Record<string, unknown> });
  const can = useCan();
  const painel = useRef<HTMLElement>(null);
  const [expandido, setExpandido] = useState<string | null>(null);
  const [lojasAbertas, setLojasAbertas] = useState(false);
  const [arrasto, setArrasto] = useState(0);
  const gesto = useRef<{ x: number; y: number; id: number; ativo: boolean } | null>(null);

  const atual = itemAtivo(modulos, path, search);
  const loja = lojas.find((l) => l.id === lojaAtualId);
  const linhaDaLoja = (
    <>
      <MarcaLoja loja={loja} cor={coresDasLojas(lojas.map((l) => l.id)).get(lojaAtualId ?? "") ?? 0} />
      <span className="gv-l">{loja?.nome ?? "…"}</span>
    </>
  );

  // Ao abrir: o módulo atual vem aberto; o foco vai para dentro; ao fechar, volta ao botão do cabeçalho.
  const eraAberta = useRef(false);
  const cancelarFoco = useRef<() => void>(() => {});
  useEffect(() => {
    if (aberta) {
      cancelarFoco.current(); // reaberta antes de o foco voltar ao botão
      eraAberta.current = true;
      setExpandido(atual?.modulo ?? null);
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
    // eslint-disable-next-line react-hooks/exhaustive-deps -- reage só ao abrir e fechar; o módulo atual e o retorno não podem reabrir a gaveta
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
        {/* uma rolagem só: o rodapé da conta não rouba a altura do menu (celular deitado, telas baixas) */}
        <div className="gv-rolo">
          <nav className="gv-nav" aria-label="Módulos">
            {modulos.map((m) => {
              if (!moduloVisivel(can, m)) return null;
              const Icon = m.icon;
              const on = atual?.modulo === m.id;
              const rotulo = (
                <>
                  <Icon className="ic" weight={on ? "fill" : "regular"} />
                  <span className="gv-l">{m.label}</span>
                  {m.emBreve && <span className="badge-soon">em breve</span>}
                </>
              );
              if (!m.grupos) {
                return (
                  <Link key={m.id} to={m.to!} activeOptions={{ exact: true }} className={`gv-it ${on ? "on" : ""}`} aria-current={on ? "page" : undefined} onClick={onFechar}>
                    {rotulo}
                  </Link>
                );
              }
              const aberto = expandido === m.id;
              return (
                <div key={m.id} className="gv-mod">
                  <button type="button" className={`gv-it ${on ? "on" : ""}`} aria-expanded={aberto} aria-controls={`gv-subs-${m.id}`} onClick={() => setExpandido(aberto ? null : m.id)}>
                    {rotulo}
                    <CaretDown className="ic gv-seta" />
                  </button>
                  <div id={`gv-subs-${m.id}`} className="gv-subs" hidden={!aberto}>
                    {gruposVisiveis(can, m).map((g, i) => {
                      const titulo = `gv-grupo-${m.id}-${i}`;
                      return (
                        <div key={g.titulo ?? i} className="gv-grupo" role="group" aria-labelledby={g.titulo ? titulo : undefined}>
                          {g.titulo && (
                            <div className="gv-t" id={titulo}>
                              {g.titulo}
                            </div>
                          )}
                          {g.itens.map((s) => (
                            <Link key={s.label + s.to} to={s.to} search={s.search as never} activeOptions={{ exact: true }} className={`gv-sub ${s === atual?.item ? "on" : ""}`} aria-label={s.nome} aria-current={s === atual?.item ? "page" : undefined} onClick={onFechar}>
                              <span>{s.label}</span>
                              {s.emBreve && <span className="badge-soon">em breve</span>}
                            </Link>
                          ))}
                        </div>
                      );
                    })}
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
                <small>{usuario?.empresa}</small>
              </div>
            </div>
            {lojas.length > 1 ? (
              <>
                <button type="button" className="gv-it gv-loja" aria-expanded={lojasAbertas} aria-controls="gv-lojas" onClick={() => setLojasAbertas((v) => !v)}>
                  {linhaDaLoja}
                  <CaretDown className="ic gv-seta" />
                </button>
                <div id="gv-lojas" className="gv-subs gv-lojas" hidden={!lojasAbertas}>
                  {/* montada só aberta: as logomarcas das outras lojas não são pedidas antes */}
                  {lojasAbertas && <GradeLojas lojas={lojas} atual={lojaAtualId} onEscolher={onLoja} />}
                </div>
              </>
            ) : (
              <div className="gv-it gv-loja">{linhaDaLoja}</div>
            )}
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
              <SeletorTamanho tam={tamanho} id="gv-tamanho" data-testid="gaveta-tamanho-tela" />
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
        </div>
      </aside>
    </div>
  );
}
