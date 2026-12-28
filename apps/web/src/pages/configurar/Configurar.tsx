import { msgErroLocal } from "../../lib/erro";
import { useSaidaSegura } from "../../lib/saida-segura";
import { reduzMovimento } from "../../lib/midia";
import { ArrowLeft, Check, X } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { useNavigate, useSearch } from "@tanstack/react-router";
import { lazy, Suspense, useCallback, useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { api, useCan, useLojaDoFormulario, useMe } from "../../lib/session";
import { marcarConviteVisto } from "../../shell/modo-campo";
import { Spinner, useToast } from "../../ui/ui";
import { ErroCarregar } from "../../ui/ErroCarregar";
import { ehTelaPasso, passoDeRetomada, soDoConvidado, TELAS, TELAS_CONVIDADO, type Ctx, type Tela, type TelaPasso } from "./comum";
import { TelaRetomar } from "./resumo";
import { TelaConvite, TelaFoto } from "./tela-convidado";
import { TelaPronto } from "./tela-pronto";
import { TelaTour } from "./tela-tour";
import { TelaCnpj, TelaLojas, TelaMarca, TelaOla, TelaSegmento } from "./telas";
import { ONB_KEY, onboardingFalhou, useMarcarPasso, useOnboarding } from "./useOnboarding";
import "./configurar.css";

// as telas que trazem formulários inteiros de outras partes do sistema (6 a 12) só baixam quando a pessoa chega nelas
const TelaDados = lazy(() => import("./tela-dados").then((m) => ({ default: m.TelaDados })));
const TelaReceber = lazy(() => import("./tela-receber").then((m) => ({ default: m.TelaReceber })));
const TelaNotas = lazy(() => import("./tela-notas").then((m) => ({ default: m.TelaNotas })));
const TelaEquipe = lazy(() => import("./tela-equipe").then((m) => ({ default: m.TelaEquipe })));
const TelaConectar = lazy(() => import("./tela-conectar").then((m) => ({ default: m.TelaConectar })));
const TelaProteger = lazy(() => import("./tela-proteger").then((m) => ({ default: m.TelaProteger })));
const TelaBolso = lazy(() => import("./tela-bolso").then((m) => ({ default: m.TelaBolso })));

const LARGURA: Partial<Record<Tela, string>> = { segmento: "mid", marca: "wide", dados: "mid", receber: "mid", notas: "mid", equipe: "mid", conectar: "mid", bolso: "mid", pronto: "mid" };

/** O título de uma tela carregada sob demanda só existe depois que o pedaço chega: o foco vai para ele aqui. */
function FocarTitulo({ palco, ativo }: { palco: RefObject<HTMLDivElement | null>; ativo: boolean }) {
  useEffect(() => {
    if (ativo) palco.current?.querySelector<HTMLElement>("[data-cfg-titulo]")?.focus({ preventScroll: true });
  }, [palco, ativo]);
  return null;
}

/**
 * «Configurar o Nitrous» (ONB-01): tela cheia, uma pergunta por vez, «Pular» sempre à vista e tudo salvo no servidor a cada passo,
 * por isso dá para retomar de qualquer aparelho (`/configurar?passo=cnpj` abre direto num passo; sem `passo`, abre em «Retomar»
 * se já houve progresso). O estado oficial é o do servidor (`/onboarding`); a tela só guarda o passo atual na URL.
 */
export function Configurar() {
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const { data: me } = useMe();
  const lojaDoPasso = useLojaDoFormulario();
  const can = useCan();
  const status = useOnboarding(!!me);
  const marcar = useMarcarPasso();
  const { passo } = useSearch({ strict: false }) as { passo?: string };
  const [ocupado, setOcupado] = useState(false);
  const [salvo, setSalvo] = useState(false);
  // o que a tela atual tem digitado e não salvo: o mesmo aviso dos formulários longos, também entre um passo e outro
  const [sujo, setSujo] = useState(false);
  const saida = useSaidaSegura(sujo);
  const aviso = useRef<number>(0);
  const palco = useRef<HTMLDivElement>(null);
  const anterior = useRef<Tela | null>(null);

  const s = status.data;
  const admin = can("config.empresa");
  // convidado: enquanto o convite não foi concluído; depois disso, quem não administra continua no fluxo curto. O passo pedido
  // na URL (cartão do Início, resumo) abre no fluxo que tem a tela dele, para quem administra e entrou por convite.
  const daEmpresa = admin && ehTelaPasso(passo) && !(TELAS_CONVIDADO as readonly string[]).includes(passo);
  const convidado = !!s?.convite && (passo === "foto" || (!daEmpresa && (s.convite.pendente || !admin)));
  const pessoal = convidado || !admin;
  const passos = !s ? [] : pessoal
    ? TELAS_CONVIDADO.flatMap((id) => s.passos.filter((p) => p.id === id))
    : s.passos.filter((p) => p.contado && !soDoConvidado(p.id));
  const fluxo: TelaPasso[] = pessoal ? passos.map((p) => p.id as TelaPasso) : [...TELAS];
  const ORDEM: Tela[] = [...(convidado ? ["convite" as const] : []), ...fluxo, "pronto"];
  // o «onde parou» do servidor inclui passos ainda sem tela: aqui vale só o que dá para abrir
  const ondeParou = passoDeRetomada(passos, fluxo);
  const noFluxo = (t: string | undefined): t is Tela => !!t && (ORDEM as string[]).includes(t);
  // tela pedida pela URL; sem ela: «Retomar» se já houve progresso marcado, senão a porta de entrada ou onde parou
  const tela: Tela | null = (() => {
    if (!s) return null;
    // sem passo com tela por fazer não há onde retomar: o resumo mostra o que falta
    if (passo === "retomar") return ondeParou === "pronto" ? "pronto" : "retomar";
    if (noFluxo(passo)) return passo;
    if (passo) return "pronto";
    const marcados = passos.some((p) => p.contado && p.origem === "marcado" && p.estado !== "pendente");
    if (marcados && ondeParou !== fluxo[0]) return ondeParou === "pronto" ? "pronto" : "retomar";
    if (convidado) return "convite";
    return noFluxo(ondeParou) ? ondeParou : "pronto";
  })();

  const ir = useCallback((t: Tela, replace = false) => {
    void nav({ to: "/configurar", search: { passo: t } as never, replace });
  }, [nav]);
  const proxima = (t: Tela): Tela => ORDEM[Math.min(ORDEM.indexOf(t) + 1, ORDEM.length - 1)];
  const anteriorDe = (t: Tela): Tela | null => { const i = ORDEM.indexOf(t); return i > 0 ? ORDEM[i - 1] : null; };
  // quem já está aqui não precisa ser trazido de novo pelo Início (modo-campo)
  useEffect(() => { if (convidado) marcarConviteVisto(); }, [convidado]);

  // troca de tela: desliza 24 px na direção da navegação + transparência (260 ms); com movimento reduzido, só transparência
  const [navegou, setNavegou] = useState(false);
  useLayoutEffect(() => {
    if (!tela || !palco.current) return;
    const de = anterior.current;
    anterior.current = tela;
    if (!de || de === tela) return;
    setNavegou(true);
    const dir = ORDEM.indexOf(tela) >= ORDEM.indexOf(de) ? 1 : -1;
    const kf = reduzMovimento() ? [{ opacity: 0 }, { opacity: 1 }] : [{ opacity: 0, transform: `translateX(${24 * dir}px)` }, { opacity: 1, transform: "none" }];
    palco.current.animate(kf, { duration: reduzMovimento() ? 140 : 260, easing: "cubic-bezier(.23,1,.32,1)" });
    window.scrollTo({ top: 0 });
    palco.current.querySelector<HTMLElement>("[data-cfg-titulo]")?.focus({ preventScroll: true });
    // eslint-disable-next-line react-hooks/exhaustive-deps -- ORDEM se refaz a cada render: o que dispara a animação é a troca de tela
  }, [tela]);
  useEffect(() => () => clearTimeout(aviso.current), []);

  const piscar = () => {
    setSalvo(true);
    clearTimeout(aviso.current);
    aviso.current = window.setTimeout(() => setSalvo(false), 1600);
  };

  const deQualquerUm = passo === "retomar" || noFluxo(passo);
  if (me && s && !admin && !convidado && !deQualquerUm) {
    return (
      <div className="cfg"><main className="cfg-main"><div className="cfg-card"><div className="cfg-scr"><div className="cfg-body">
        <h1>Apenas o administrador da empresa configura o Nitrous</h1>
        <p className="cfg-lead">Solicite ao administrador ou prossiga para o Início.</p>
      </div><footer className="cfg-foot"><button type="button" className="btn primary xl" onClick={() => void nav({ to: "/" })}>Ir para o Início</button></footer></div></div></main></div>
    );
  }
  if (me && !s && onboardingFalhou(status)) return <div className="cfg"><main className="cfg-main" style={{ alignItems: "center" }}><ErroCarregar q={status} oque="o andamento da configuração" /></main></div>;
  if (!me || !s || !tela) return <div className="cfg"><main className="cfg-main" style={{ alignItems: "center" }}><Spinner /></main></div>;

  const avancar = async (estado: "feito" | "pulado", antes?: () => Promise<boolean>) => {
    if (ocupado) return;
    // «Pular» nas boas-vindas do convidado pula o fluxo inteiro
    if (tela === "convite") return sair("pular");
    if (!ehTelaPasso(tela)) return;
    if (estado === "pulado" && !antes && !(await saida.confirmar())) return;
    setOcupado(true);
    try {
      if (antes && !(await antes())) return;
      await marcar.mutateAsync({ passo: tela, estado });
      piscar();
      ir(proxima(tela));
    } catch (e) {
      toast(msgErroLocal(e, "Não foi possível salvar. Tente novamente."), "erro");
    } finally {
      setOcupado(false);
    }
  };
  const sair = async (acao: "pular" | "depois" | "concluir") => {
    if (ocupado || !(await saida.confirmar())) return;
    setOcupado(true);
    try {
      if (!pessoal) {
        const r = acao === "pular"
          ? await api.call(api.client.POST("/onboarding/pular-tudo"))
          : await api.call(api.client.POST("/onboarding/concluir", { body: { acao: acao === "concluir" ? "concluir" : "dispensar" } }));
        qc.setQueryData(ONB_KEY, r);
      } else if (convidado && acao !== "depois") {
        await marcar.mutateAsync({ passo: "convidado", estado: acao === "pular" ? "pulado" : "feito" });
      }
      await qc.invalidateQueries({ queryKey: ["me"] });
      saida.liberar();
      await nav({ to: "/" });
    } catch (e) {
      toast(msgErroLocal(e, "Não foi possível sair agora. Tente novamente."), "erro");
      setOcupado(false);
    }
  };

  const ant = anteriorDe(tela);
  const voltar = async () => { if (ant && (await saida.confirmar())) ir(ant); };
  const ctx: Ctx = {
    me, loja: lojaDoPasso, status: s, pessoal, convidado, passos, ondeParou, ocupado, temVoltar: !!ant && tela !== "retomar", voltar: () => void voltar(),
    marcarSujo: setSujo, descartar: saida.confirmar, ir, continuar: (antes, estado) => avancar(estado ?? "feito", antes), sair,
  };
  const emPasso = ehTelaPasso(tela);
  // a senha do convidado já conta como o primeiro passo do fluxo curto
  const antes = convidado ? 1 : 0;
  const total = passos.length + antes;
  const idx = emPasso ? passos.findIndex((p) => p.id === tela) + antes : -1;
  const grupo = pessoal ? "Seu acesso" : passos[idx]?.grupo;
  const feitos = passos.filter((p) => p.estado === "feito").length + antes;
  const semProg = tela === "retomar";
  const barra = emPasso ? Math.max(0, idx) / Math.max(1, total) : tela === "pronto" ? Math.min(1, feitos / Math.max(1, total)) : 0;
  const rotulo = emPasso ? <><b>{grupo}</b> · {idx + 1} de {total}</> : tela === "pronto" ? <><b>Concluído</b> · {feitos} de {total} feitos</> : tela === "convite" ? <b>Seu acesso</b> : null;

  return (
    <div className={`cfg${semProg ? " sem-prog" : ""}${!emPasso && tela !== "convite" ? " sem-skip" : ""}${!ctx.temVoltar ? " sem-voltar" : ""}`} data-testid="configurar" data-tela={tela}>
      <header className="cfg-top">
        <div className="cfg-l">
          <button type="button" className="cfg-ibtn cfg-back" aria-label="Voltar" onClick={ctx.voltar} disabled={!ctx.temVoltar}><ArrowLeft className="ic" /></button>
          <span className="cfg-logo-w"><img className="cfg-logo claro" src="/logo.svg" alt="Nitrous" /><img className="cfg-logo escuro" src="/logo-escuro.svg" alt="" /></span>
        </div>
        <div className="cfg-prog">
          <div className="cfg-trk" role="progressbar" aria-label="Progresso da configuração" aria-valuemin={0} aria-valuemax={total} aria-valuenow={emPasso ? Math.max(0, idx) : feitos}>
            <i style={{ transform: `scaleX(${barra})` }} />
          </div>
          <span className="cfg-lbl" aria-live="polite" data-testid="cfg-rotulo">{rotulo}</span>
        </div>
        <div className="cfg-r">
          <span className={`cfg-saved${salvo ? " on" : ""}`} role="status" data-testid="cfg-salvo"><Check className="ic" weight="bold" />{salvo ? "Salvo" : ""}</span>
          <button type="button" className="btn ghost cfg-later" onClick={() => void sair("depois")} data-testid="cfg-depois" title="Concluir depois"><X className="ic" aria-hidden="true" /><span>Concluir depois</span></button>
          <button type="button" className="cfg-skip" onClick={() => void avancar("pulado")} data-testid="cfg-pular">Pular</button>
        </div>
      </header>
      <main className="cfg-main">
        <div className={`cfg-card ${LARGURA[tela] ?? ""}`.trim()}>
          <div ref={palco}>
            <Suspense key={tela} fallback={<div className="cfg-body"><Spinner /></div>}>
              {tela === "ola" && <TelaOla ctx={ctx} />}
              {/* `key` pela loja: o CNPJ e as lojas copiam os dados uma vez só; se outra aba troca de loja, o passo recomeça com os dados da nova, em vez de gravar os da antiga nela */}
              {tela === "cnpj" && <TelaCnpj key={ctx.loja} ctx={ctx} />}
              {tela === "segmento" && <TelaSegmento ctx={ctx} />}
              {tela === "lojas" && <TelaLojas key={ctx.loja} ctx={ctx} />}
              {tela === "marca" && <TelaMarca ctx={ctx} />}
              {tela === "dados" && <TelaDados ctx={ctx} />}
              {tela === "receber" && <TelaReceber ctx={ctx} />}
              {tela === "notas" && <TelaNotas ctx={ctx} />}
              {tela === "equipe" && <TelaEquipe ctx={ctx} />}
              {tela === "conectar" && <TelaConectar ctx={ctx} />}
              {tela === "proteger" && <TelaProteger ctx={ctx} />}
              {tela === "bolso" && <TelaBolso ctx={ctx} />}
              {tela === "tour" && <TelaTour ctx={ctx} />}
              {tela === "convite" && <TelaConvite ctx={ctx} />}
              {tela === "foto" && <TelaFoto ctx={ctx} />}
              {tela === "retomar" && <TelaRetomar ctx={ctx} />}
              {tela === "pronto" && <TelaPronto ctx={ctx} />}
              <FocarTitulo palco={palco} ativo={navegou} />
            </Suspense>
          </div>
        </div>
      </main>
      {saida.node}
    </div>
  );
}
