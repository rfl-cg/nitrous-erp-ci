import { msgErroLocal } from "../../lib/erro";
import { reduzMovimento } from "../../lib/midia";
import { ArrowLeft, Check } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { useNavigate, useSearch } from "@tanstack/react-router";
import { lazy, Suspense, useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { api, useCan, useMe } from "../../lib/session";
import { Spinner, useToast } from "../../ui/ui";
import { ErroCarregar } from "../../ui/ErroCarregar";
import { ehTelaPasso, Focar, TELAS, type Ctx, type Tela } from "./comum";
import { TelaRetomar, TelaFim } from "./resumo";
import { TelaCnpj, TelaLojas, TelaMarca, TelaOla, TelaSegmento } from "./telas";
import { ONB_KEY, onboardingFalhou, useMarcarPasso, useOnboarding } from "./useOnboarding";
import "./configurar.css";

// Telas 6 a 9 (ONB-02): cada uma no seu pedaço, carregada só quando a pessoa chega nela.
const TelaDados = lazy(() => import("./tela-dados").then((m) => ({ default: m.TelaDados })));
const TelaReceber = lazy(() => import("./tela-receber").then((m) => ({ default: m.TelaReceber })));
const TelaNotas = lazy(() => import("./tela-notas").then((m) => ({ default: m.TelaNotas })));
const TelaEquipe = lazy(() => import("./tela-equipe").then((m) => ({ default: m.TelaEquipe })));

const GRUPO: Record<string, string> = { ola: "Boas-vindas", cnpj: "Sua empresa", segmento: "Sua empresa", lojas: "Sua empresa", marca: "Sua empresa", dados: "Seu dia a dia", receber: "Seu dia a dia", notas: "Seu dia a dia", equipe: "Equipe e segurança" };
const LARGURA: Partial<Record<Tela, string>> = { segmento: "mid", marca: "wide", dados: "mid", receber: "mid", notas: "mid", equipe: "mid", fim: "mid", retomar: "" };
const ORDEM: Tela[] = [...TELAS, "fim"];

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
  const can = useCan();
  const status = useOnboarding(!!me);
  const marcar = useMarcarPasso();
  const { passo } = useSearch({ strict: false }) as { passo?: string };
  const [ocupado, setOcupado] = useState(false);
  const [salvo, setSalvo] = useState(false);
  const aviso = useRef<number>(0);
  const palco = useRef<HTMLDivElement>(null);
  const anterior = useRef<Tela | null>(null);

  const s = status.data;
  // tela pedida pela URL; sem ela: «Retomar» se já houve progresso marcado, senão onde parou
  const tela: Tela | null = (() => {
    if (!s) return null;
    if (ehTelaPasso(passo)) return passo;
    if (passo) return "fim";
    const marcados = s.passos.some((p) => p.contado && p.origem === "marcado" && p.estado !== "pendente");
    if (marcados && s.onde_parou !== "ola") return "retomar";
    return ehTelaPasso(s.onde_parou) ? s.onde_parou : "fim";
  })();

  const ir = useCallback((t: Tela, replace = false) => {
    void nav({ to: "/configurar", search: { passo: t } as never, replace });
  }, [nav]);
  const proxima = (t: Tela): Tela => ORDEM[Math.min(ORDEM.indexOf(t) + 1, ORDEM.length - 1)];
  const anteriorDe = (t: Tela): Tela | null => { const i = ORDEM.indexOf(t); return i > 0 ? ORDEM[i - 1] : null; };

  // troca de tela: desliza 24 px na direção da navegação + transparência (260 ms); com movimento reduzido, só transparência
  useLayoutEffect(() => {
    if (!tela || !palco.current) return;
    const de = anterior.current;
    anterior.current = tela;
    if (!de || de === tela) return;
    const dir = ORDEM.indexOf(tela) >= ORDEM.indexOf(de) ? 1 : -1;
    const kf = reduzMovimento() ? [{ opacity: 0 }, { opacity: 1 }] : [{ opacity: 0, transform: `translateX(${24 * dir}px)` }, { opacity: 1, transform: "none" }];
    palco.current.animate(kf, { duration: reduzMovimento() ? 140 : 260, easing: "cubic-bezier(.23,1,.32,1)" });
    window.scrollTo({ top: 0 });
    palco.current.querySelector<HTMLElement>("[data-cfg-titulo]")?.focus({ preventScroll: true });
  }, [tela]);
  useEffect(() => () => clearTimeout(aviso.current), []);

  const piscar = () => {
    setSalvo(true);
    clearTimeout(aviso.current);
    aviso.current = window.setTimeout(() => setSalvo(false), 1600);
  };

  if (me && !can("config.empresa")) {
    return (
      <div className="cfg"><main className="cfg-main"><div className="cfg-card"><div className="cfg-scr"><div className="cfg-body">
        <h1>Só quem administra a empresa configura o Nitrous</h1>
        <p className="cfg-lead">Peça a quem administra, ou siga para o Início.</p>
      </div><footer className="cfg-foot"><button type="button" className="btn primary xl" onClick={() => void nav({ to: "/" })}>Ir para o Início</button></footer></div></div></main></div>
    );
  }
  if (me && !s && onboardingFalhou(status)) return <div className="cfg"><main className="cfg-main" style={{ alignItems: "center" }}><ErroCarregar q={status} oque="o andamento da configuração" /></main></div>;
  if (!me || !s || !tela) return <div className="cfg"><main className="cfg-main" style={{ alignItems: "center" }}><Spinner /></main></div>;

  const avancar = async (estado: "feito" | "pulado", antes?: () => Promise<boolean>) => {
    if (!ehTelaPasso(tela) || ocupado) return;
    setOcupado(true);
    try {
      if (antes && !(await antes())) return;
      await marcar.mutateAsync({ passo: tela, estado });
      piscar();
      ir(proxima(tela));
    } catch (e) {
      toast(msgErroLocal(e, "Não foi possível salvar. Tente de novo."), "erro");
    } finally {
      setOcupado(false);
    }
  };
  const sair = async (acao: "pular" | "depois") => {
    if (ocupado) return;
    setOcupado(true);
    try {
      const r = acao === "pular"
        ? await api.call(api.client.POST("/onboarding/pular-tudo"))
        : await api.call(api.client.POST("/onboarding/concluir", { body: { acao: "dispensar" } }));
      qc.setQueryData(ONB_KEY, r);
      await qc.invalidateQueries({ queryKey: ["me"] });
      await nav({ to: "/" });
    } catch (e) {
      toast(msgErroLocal(e, "Não foi possível sair agora. Tente de novo."), "erro");
      setOcupado(false);
    }
  };

  const ant = anteriorDe(tela);
  const ctx: Ctx = {
    me, loja: me.loja_atual.id, status: s, ocupado, temVoltar: !!ant && tela !== "retomar", voltar: () => ant && ir(ant),
    ir, continuar: (antes) => avancar("feito", antes), pular: () => avancar("pulado"), sair,
  };
  const emPasso = ehTelaPasso(tela);
  const idx = emPasso ? TELAS.indexOf(tela) : -1;
  const total = s.passos.filter((p) => p.contado).length;
  const grupo = GRUPO[tela];
  const feitos = s.feitos;
  const semProg = tela === "retomar";
  const barra = emPasso ? idx / total : tela === "fim" ? Math.min(1, feitos / Math.max(1, s.total)) : 0;
  const rotulo = emPasso ? <><b>{grupo}</b> · {idx + 1} de {total}</> : tela === "fim" ? <><b>Sua empresa</b> · {feitos} de {s.total} feitos</> : null;

  return (
    <div className={`cfg${semProg ? " sem-prog" : ""}${!emPasso ? " sem-skip" : ""}${!ctx.temVoltar ? " sem-voltar" : ""}`} data-testid="configurar" data-tela={tela}>
      <header className="cfg-top">
        <div className="cfg-l">
          <button type="button" className="cfg-ibtn cfg-back" aria-label="Voltar" onClick={ctx.voltar} disabled={!ctx.temVoltar}><ArrowLeft className="ic" /></button>
          <span className="cfg-logo-w"><img className="cfg-logo claro" src="/logo.svg" alt="Nitrous" /><img className="cfg-logo escuro" src="/logo-escuro.svg" alt="" /></span>
        </div>
        <div className="cfg-prog">
          <div className="cfg-trk" role="progressbar" aria-label="Progresso da configuração" aria-valuemin={0} aria-valuemax={total} aria-valuenow={emPasso ? idx : feitos}>
            <i style={{ transform: `scaleX(${barra})` }} />
          </div>
          <span className="cfg-lbl" aria-live="polite" data-testid="cfg-rotulo">{rotulo}</span>
        </div>
        <div className="cfg-r">
          <span className={`cfg-saved${salvo ? " on" : ""}`} role="status" data-testid="cfg-salvo"><Check className="ic" weight="bold" />{salvo ? "Salvo" : ""}</span>
          <button type="button" className="btn ghost cfg-later" onClick={() => void sair("depois")} data-testid="cfg-depois">Terminar depois</button>
          <button type="button" className="cfg-skip" onClick={() => void avancar("pulado")} data-testid="cfg-pular">Pular</button>
        </div>
      </header>
      <main className="cfg-main">
        <div className={`cfg-card ${LARGURA[tela] ?? ""}`.trim()}>
          <div ref={palco}>
            {tela === "ola" && <TelaOla ctx={ctx} />}
            {tela === "cnpj" && <TelaCnpj ctx={ctx} />}
            {tela === "segmento" && <TelaSegmento ctx={ctx} />}
            {tela === "lojas" && <TelaLojas ctx={ctx} />}
            {tela === "marca" && <TelaMarca ctx={ctx} />}
            <Suspense fallback={<div className="cfg-body"><Spinner /></div>}>
              {tela === "dados" && <TelaDados ctx={ctx} />}
              {tela === "receber" && <TelaReceber ctx={ctx} />}
              {tela === "notas" && <TelaNotas ctx={ctx} />}
              {tela === "equipe" && <TelaEquipe ctx={ctx} />}
              {emPasso && <Focar key={tela} />}
            </Suspense>
            {tela === "retomar" && <TelaRetomar ctx={ctx} />}
            {tela === "fim" && <TelaFim ctx={ctx} />}
          </div>
        </div>
      </main>
    </div>
  );
}
