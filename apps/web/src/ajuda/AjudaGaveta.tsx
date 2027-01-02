// YT-08: ajuda da tela. Gaveta à direita no computador (a página continua ao lado) e folha que sobe no toque.
// Carregada só na primeira abertura (lazy no Shell); os textos vêm de um chunk à parte (textos.ts).
import { reduzMovimento } from "../lib/midia";
import { ArrowLeft, CaretRight, ChatCenteredDots, Info, Question, Sparkle, Warning, X } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useLocation } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { abrirAssistente } from "../assistente-ia/eventos";
import { useCan, useMe } from "../lib/session";
import { useModoUI } from "../shell/modo-ui";
import { Drawer, Sheet } from "../ui/ui";
import "./ajuda.css";
import { Novidades } from "./Novidades";

const GERAIS: [string, string[]][] = [["Buscar ou pular para", ["Ctrl", "K"]], ["Abrir esta ajuda", ["?"]], ["Abrir o Assistente", ["Ctrl", "J"]], ["Fechar painéis", ["Esc"]]];
const SUGESTOES = ["Como faço para começar nesta tela?", "O que posso fazer aqui?"];

const Teclas = ({ t }: { t: string[] }) => <>{t.map((k) => <span key={k} className="kbd">{k}</span>)}</>;

function Atalhos({ da }: { da?: [string, string[]][] }) {
  const toque = useModoUI() !== "desktop";
  if (toque) return null; // sem teclado físico no toque
  return (
    <section className="hsec" aria-label="Atalhos">
      <h3>Atalhos</h3>
      <dl className="atl">
        {da?.length ? <dt className="sub" style={{ marginTop: 0 }}>Nesta tela</dt> : null}
        {da?.map(([n, t]) => <div className="atl-l" key={n}><dt>{n}</dt><dd><Teclas t={t} /></dd></div>)}
        {da?.length ? <dt className="sub">Em todo o sistema</dt> : null}
        {GERAIS.map(([n, t]) => <div className="atl-l" key={n}><dt>{n}</dt><dd><Teclas t={t} /></dd></div>)}
      </dl>
    </section>
  );
}

// IA-01: o «Perguntar ao Assistente» virou porta de entrada: abre o painel do Assistente (um motor, uma conversa) já com o contexto da tela.
function Assistente({ contexto, sugestoes, onAbrir }: { contexto: string; sugestoes: string[]; onAbrir: () => void }) {
  const can = useCan();
  const semIa = !can("ia.usar") ? "O seu grupo de acesso não usa o Assistente. Solicite a liberação ao administrador." : "";
  const abrir = (pergunta?: string) => { onAbrir(); abrirAssistente({ pergunta, contexto }); };
  return (
    <section className="ia" aria-label="Perguntar ao Assistente">
      <h3><Sparkle className="ic" weight="fill" />Perguntar ao Assistente</h3>
      <span className="ctx" title="O Assistente recebe a tela e os filtros atuais"><Info className="ic" /><span>Contexto: {contexto}</span></span>
      <span className="muted">Tira dúvidas sobre esta tela e, no Assistente completo, também lança, cadastra e cria, sempre pedindo a sua confirmação.</span>
      {semIa ? <div className="alert"><Info className="ic" /><div>{semIa}</div></div> : (
        <>
          <div className="sug">{sugestoes.map((s) => <button key={s} type="button" onClick={() => abrir(s)}>{s}</button>)}</div>
          <button type="button" className="btn primary" onClick={() => abrir()}><Sparkle className="ic" />Abrir o Assistente <span className="kbd">Ctrl J</span></button>
        </>
      )}
      <span className="muted">Usa as mesmas permissões do seu grupo: permite consultar e fazer apenas o que ele autoriza.</span>
    </section>
  );
}

export default function AjudaGaveta({ onFechar, reportar }: { onFechar: () => void; reportar?: () => void }) {
  const modo = useModoUI();
  const toque = modo !== "desktop";
  const celular = modo === "celular";
  const loc = useLocation();
  const { data: me } = useMe();
  const [aberta, setAberta] = useState(toque);
  const titulo = useRef<HTMLHeadingElement>(null);
  const textos = useQuery({ queryKey: ["ajuda-textos"], queryFn: () => import("./textos"), staleTime: Infinity });
  const ajuda = textos.data?.acharAjuda(loc.pathname);
  // entra deslizando: monta fechada e abre no quadro seguinte (no toque a folha tem a própria animação)
  useEffect(() => { const r = requestAnimationFrame(() => setAberta(true)); return () => cancelAnimationFrame(r); }, []);
  useEffect(() => { titulo.current?.focus({ preventScroll: true }); }, []);
  const fechar = () => {
    if (toque) return onFechar();
    setAberta(false);
    setTimeout(onFechar, reduzMovimento() ? 0 : 300);
  };
  const rota = ajuda?.tela ?? loc.pathname;
  // só os NOMES dos filtros da query seguem para a IA (os valores podem ter dado de cliente)
  const chaves = [...new Set([...new URLSearchParams(typeof loc.searchStr === "string" ? loc.searchStr : "").keys()])];
  const busca = chaves.length ? ` · filtros: ${chaves.join(", ")}` : "";
  const contexto = `${rota}${busca} · ${me?.loja_atual.nome ?? "loja atual"}`;

  const corpo = (
    <div className="ajuda">
      <div className="sh-head">
        {celular ? <button type="button" className="icon-btn" onClick={fechar} aria-label="Fechar ajuda"><ArrowLeft className="ic" /></button> : <span className="wi"><Question className="ic" weight="bold" /></span>}
        <h2 ref={titulo} tabIndex={-1}>Ajuda<span className="rota">{rota}</span></h2>
        {!celular && <button type="button" className="icon-btn" onClick={fechar} aria-label="Fechar ajuda"><X className="ic" /></button>}
      </div>
      <div className="sh-body" aria-busy={textos.isPending}>
        <Novidades />
        {textos.isPending ? (
          <><section className="hsec" role="status" aria-label="Carregando a ajuda"><span className="sk" style={{ width: "40%", height: 12 }} /><span className="sk" style={{ width: "100%", height: 14 }} /><span className="sk" style={{ width: "90%", height: 14 }} /><span className="sk" style={{ width: "60%", height: 14 }} /></section><Atalhos /></>
        ) : textos.isError ? (
          <><div className="alert dan" role="alert"><Warning className="ic" /><div><b>Não foi possível carregar a ajuda desta tela.</b> Os atalhos e o Assistente continuam disponíveis. <button type="button" className="lnk" onClick={() => void textos.refetch()}>Tentar novamente</button></div></div><Atalhos /><Assistente contexto={contexto} sugestoes={SUGESTOES} onAbrir={onFechar} /></>
        ) : ajuda ? (
          <>
            <section className="hsec"><h3>Nesta tela</h3><p>{ajuda.texto}</p></section>
            {ajuda.como?.length ? (
              <section className="hsec"><h3>Instruções</h3>
                <div className="como">{ajuda.como.map((c) => <details key={c.titulo}><summary>{c.titulo}<CaretRight className="ic" /></summary><ol>{c.passos.map((p) => <li key={p}>{p}</li>)}</ol></details>)}</div>
              </section>
            ) : null}
            <Atalhos da={ajuda.atalhos} />
            <Assistente contexto={contexto} sugestoes={ajuda.sugestoes ?? SUGESTOES} onAbrir={onFechar} />
          </>
        ) : (
          <>
            <div className="vazio-h"><b>Ainda não há ajuda para esta tela.</b>Consulte o Assistente abaixo: ele recebe a tela e os filtros atuais.</div>
            <Atalhos /><Assistente contexto={contexto} sugestoes={SUGESTOES} onAbrir={onFechar} />
          </>
        )}
      </div>
      {reportar && (
        <div className="sh-foot">
          <span className="muted">Problema nesta tela?</span>
          <button type="button" className="btn sm ghost" onClick={() => { onFechar(); reportar(); }}><ChatCenteredDots className="ic" />Reportar problema</button>
        </div>
      )}
    </div>
  );
  if (toque) return <Sheet open onClose={fechar} title="Ajuda" bare>{corpo}</Sheet>;
  return <Drawer open={aberta} onClose={fechar} label="Ajuda">{corpo}</Drawer>;
}
