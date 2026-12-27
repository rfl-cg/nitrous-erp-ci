// CO-05: Modo ligação (design/modo-ligacao-preview.html): conversa por voz ao vivo, sem segurar o microfone. Carregado só ao tocar em «Ligar».
// Fluxo: «Conheça a voz» → ligação (orb, legenda, mudo, cartões, desligar) → resumo. O texto de cada fala segue pelo MESMO caminho do chat
// (`processar`): comandos locais primeiro, IA só quando precisa, «confirmo» ou o toque para gravar. O áudio nunca é guardado.
import { reduzMovimento } from "../../../lib/midia";
import { ArrowRight, BluetoothConnected, Check, ClosedCaptioning, DeviceMobile, Info, Lock, Microphone, MicrophoneSlash, Phone, PhoneDisconnect, Play, ShoppingCart, SpeakerHigh, WifiSlash, X } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useLayer } from "../../../ui/layers";
import type { Cartao, Toque } from "../Cartoes";
import type { Transporte } from "../../../lib/voz";
import { criarLigacao, type Turno } from "./controle";
import { estadoInicial, orbDe, statusDe, type Estado, type Resumo } from "./maquina";
import { aparelhoGrava, aparelhoReconheceVoz, falaNavegador, FRASE_AMOSTRA, provedorDoAparelho, rotaDeAudio, type EscolhaVoz, type Provedor, type Rota } from "./provedor";
import "./ligacao.css";
import { usdDeMicro } from "../../../lib/numeros";
import { gravarJson, lerJson } from "../../../lib/armazenamento";
import { radiosTeclado } from "../../../ui/useAbasTeclado";

const Cartoes = lazy(() => import("../Cartoes"));

export type PropsLigacao = {
  transporte: Transporte;
  servidorLigado: boolean;
  online: boolean;
  gasto?: { gasto: number; teto: number };
  processar: (texto: string) => Promise<Turno>;
  tocar: (t: Toque) => Promise<Turno>;
  liberar: (codigo: string) => Promise<Turno>;
  /** Volta ao chat (a conversa falada já está no histórico do assistente). */
  aoFechar: () => void;
};

type Prefs = { voz: EscolhaVoz; bargeIn: boolean; legendas: boolean };
const PREFS_PADRAO: Prefs = { voz: "auto", bargeIn: true, legendas: true };
const CHAVE = "nitrous:ia-ligacao";
const lerPrefs = (): Prefs => ({ ...PREFS_PADRAO, ...lerJson<Partial<Prefs>>("local", CHAVE, {}) });
const gravarPrefs = (p: Prefs) => gravarJson("local", CHAVE, p); // sem armazenamento: vale só nesta ligação

const mm = (s: number) => `${String(Math.floor(s / 60)).padStart(2, "0")}:${String(s % 60).padStart(2, "0")}`;

/** O orb: formas sólidas; o nível (0–1) chega pela variável --lvl, escrita direto no elemento (sem render do React). */
function Orb({ orbRef, st }: { orbRef: React.RefObject<HTMLDivElement | null>; st: string }) {
  return (
    <div className="orb" ref={orbRef} data-st={st} aria-hidden="true">
      <i className="ring" />
      <div className="lv"><i className="bl b4" /><i className="bl b1" /><i className="bl b2" /><i className="bl b3" /><i className="core" /></div>
    </div>
  );
}

function Interruptor({ marcado, aoMudar, rotulo, ajuda, id }: { marcado: boolean; aoMudar: (v: boolean) => void; rotulo: string; ajuda: string; id: string }) {
  return (
    <div className="tgl">
      <span id={id}>{rotulo}<small>{ajuda}</small></span>
      <button type="button" className="sw" role="switch" aria-checked={marcado} aria-labelledby={id} onClick={() => aoMudar(!marcado)} />
    </div>
  );
}

function ConhecaAVoz({ prefs, aoMudar, aoIniciar, aoFechar, temEscuta, temFala, servidor }: { prefs: Prefs; aoMudar: (p: Prefs) => void; aoIniciar: () => void; aoFechar: () => void; temEscuta: boolean; temFala: boolean; servidor: boolean }) {
  const ref = useRef<HTMLDivElement>(null);
  const [amostra, setAmostra] = useState<EscolhaVoz | null>(null);
  const fala = useRef<ReturnType<typeof falaNavegador> | null>(null);
  useLayer(true, ref, aoFechar, true);
  useEffect(() => () => fala.current?.parar(), []);
  const ouvir = (v: EscolhaVoz) => {
    if (amostra === v) { fala.current?.parar(); return setAmostra(null); }
    fala.current?.parar();
    fala.current = falaNavegador(() => v);
    setAmostra(v);
    fala.current.falar(FRASE_AMOSTRA, () => setAmostra((a) => (a === v ? null : a)));
  };
  const linhas: [EscolhaVoz, string, string][] = [["auto", "Automática", "A melhor voz pt-BR do aparelho"], ["f", "Voz do aparelho — Feminina", "pt-BR · sem custo"], ["m", "Voz do aparelho — Masculina", "pt-BR · sem custo"]];
  return createPortal(
    <div className="lig-scrim" data-testid="ligacao-voz-fundo">
      <div ref={ref} className="lig-vs" role="dialog" aria-modal="true" aria-label="Amostra da voz" data-testid="ligacao-voz">
        <div className="vs-h">
          <div><h3>Amostra da voz</h3><p className="sub">Selecione a voz do assistente. É possível alterar depois.</p></div>
          <button type="button" className="icon-btn" onClick={aoFechar} aria-label="Fechar"><X className="ic" /></button>
        </div>
        <div className="grp-t">Português brasileiro</div>
        <div className="vl" role="radiogroup" aria-label="Voz" {...radiosTeclado()}>
          {linhas.map(([v, nome, nota]) => (
            <div className="vrow" role="radio" aria-checked={prefs.voz === v} key={v}>
              <button type="button" className="pick" onClick={() => aoMudar({ ...prefs, voz: v })}><span className="rd" /><span>{nome}<small>{nota}</small></span></button>
              <button type="button" className="amostra" aria-pressed={amostra === v} onClick={() => ouvir(v)} disabled={!temFala} aria-label={`Ouvir a voz ${nome}`}>
                {amostra === v ? <span className="lendo" aria-hidden="true"><i /><i /><i /></span> : <Play className="ic sm" weight="fill" />}<span>{amostra === v ? "Parar" : "Ouvir"}</span>
              </button>
            </div>
          ))}
        </div>
        <div className="grp-t">Vozes naturais <span className="tag">em breve</span></div>
        <div className="vl">
          {[["Ipê", "voz de nuvem, mais natural"], ["Cerrado", "voz de nuvem, mais natural"]].map(([n, d]) => (
            <div className="vrow dis" aria-disabled="true" key={n}><span className="pick"><span className="rd" /><span>{n}<small>{d}</small></span></span><Lock className="ic sm" /></div>
          ))}
        </div>
        <Interruptor id="lig-sw-barge" marcado={prefs.bargeIn} aoMudar={(v) => aoMudar({ ...prefs, bargeIn: v })} rotulo="Interromper ao falar" ajuda="Quando você fala, o assistente para imediatamente." />
        <Interruptor id="lig-sw-leg" marcado={prefs.legendas} aoMudar={(v) => aoMudar({ ...prefs, legendas: v })} rotulo="Mostrar legendas" ajuda="Texto da última frase durante a ligação." />
        {temEscuta && !aparelhoReconheceVoz() && servidor && <div className="privac info" data-testid="ligacao-aviso-servidor"><Info className="ic" /><span>Este aparelho não reconhece voz. Trechos curtos de áudio são enviados ao servidor apenas para transcrição; nada é armazenado.</span></div>}
        {!temEscuta && <div className="privac aviso" role="status" data-testid="ligacao-sem-voz"><Info className="ic" /><span>Este aparelho não reconhece voz{servidor ? " e não consegue gravar o áudio" : ", e o servidor não transcreve"}. Use o chat por texto.</span></div>}
        {temEscuta && !temFala && <div className="privac aviso" role="status"><Info className="ic" /><span>Este aparelho não tem voz para ler as respostas. A ligação exibe o conteúdo em legendas.</span></div>}
        {temEscuta && aparelhoReconheceVoz() && <div className="privac info" data-testid="ligacao-aviso-navegador"><Info className="ic" /><span>O reconhecimento usa o serviço de voz do navegador.</span></div>}
        <div className="privac"><Lock className="ic" /><span>O áudio não é armazenado. Apenas o texto da conversa fica no histórico.</span></div>
        <button type="button" className="btn primary big" onClick={aoIniciar} disabled={!temEscuta} data-testid="ligacao-iniciar"><Phone className="ic" weight="fill" />Iniciar ligação</button>
      </div>
    </div>,
    document.body,
  );
}

function Chamada({ p, prefs, provedor, aoEncerrar }: { p: PropsLigacao; prefs: Prefs; provedor: Provedor; aoEncerrar: (r: Resumo, segundos: number) => void }) {
  const [s, setS] = useState<Estado>(() => estadoInicial({ bargeIn: prefs.bargeIn, falar: provedor.fala.suportado, online: p.online }));
  const [cartoes, setCartoes] = useState<Cartao[]>([]);
  const [novos, setNovos] = useState(0);
  const [painel, setPainel] = useState(false);
  const [legendas, setLegendas] = useState(prefs.legendas);
  const [seg, setSeg] = useState(0);
  const [rota, setRota] = useState<Rota>({ tipo: "vol", rotulo: "Alto-falante" });
  const [texto, setTexto] = useState("");
  const raiz = useRef<HTMLDivElement>(null);
  const orb = useRef<HTMLDivElement>(null);
  const desligar = useRef<HTMLButtonElement>(null);
  const nivelAlvo = useRef(0);
  const props = useRef(p);
  props.current = p;
  const estadoRef = useRef(s);
  estadoRef.current = s;
  const painelRef = useRef(painel);
  painelRef.current = painel;
  const ctl = useRef<ReturnType<typeof criarLigacao> | null>(null);
  const segRef = useRef(0);
  segRef.current = seg;
  const saiu = useRef(false);

  // a ligação é criada uma vez; as props mais novas chegam por `props.current`
  useEffect(() => {
    let ativo = true;
    const c = criarLigacao({
      provedor,
      estado: { bargeIn: prefs.bargeIn, falar: provedor.fala.suportado, online: props.current.online },
      processar: (t) => props.current.processar(t),
      aoMudar: (e) => {
        if (!ativo) return;
        setS(e);
        if (e.fase === "encerrada" && !saiu.current) { saiu.current = true; aoEncerrar(e.resumo, segRef.current); }
      },
      aoTurno: (t) => { if (t.cartoes.length) { setCartoes(t.cartoes); setNovos((n) => (painelRef.current ? 0 : n + t.cartoes.length)); } },
      aoNivel: (n) => { nivelAlvo.current = Math.max(nivelAlvo.current, n); },
    });
    ctl.current = c;
    c.iniciar();
    return () => { ativo = false; c.encerrar(); };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- a ligação abre uma vez na montagem; o que muda depois chega por refs
  }, []);

  useEffect(() => { ctl.current?.despachar({ t: "rede", online: p.online }); }, [p.online]);
  useEffect(() => { ctl.current?.despachar({ t: "config", bargeIn: prefs.bargeIn }); }, [prefs.bargeIn]);

  // aba escondida ou tela apagada: o microfone não fica aberto às escondidas. Silencia e mostra «Em pausa»; quem volta toca em «Mudo»
  useEffect(() => {
    const aoMudarVisibilidade = () => { if (document.visibilityState === "hidden" && !estadoRef.current.mudo) ctl.current?.despachar({ t: "mudo", valor: true, auto: true }); };
    document.addEventListener("visibilitychange", aoMudarVisibilidade);
    return () => document.removeEventListener("visibilitychange", aoMudarVisibilidade);
  }, []);

  // cronômetro: não conta enquanto a ligação está em pausa
  const pausada = s.fase === "pausa";
  useEffect(() => {
    if (pausada) return;
    const i = setInterval(() => setSeg((x) => x + 1), 1000);
    return () => clearInterval(i);
  }, [pausada]);

  // rota de áudio (o aparelho escolhe o fone; aqui só se mostra)
  useEffect(() => {
    let vivo = true;
    const ler = () => void rotaDeAudio().then((r) => vivo && setRota(r));
    ler();
    navigator.mediaDevices?.addEventListener?.("devicechange", ler);
    return () => { vivo = false; navigator.mediaDevices?.removeEventListener?.("devicechange", ler); };
  }, []);

  // nível do orb: fala da pessoa (medida), voz do assistente (ondulação) ou calma; só escreve --lvl, que o CSS transforma em escala
  useEffect(() => {
    if (reduzMovimento()) return;
    let f = 0;
    let v = 0;
    const t0 = performance.now();
    const laco = (t: number) => {
      const fase = estadoRef.current.fase;
      const alvo = fase === "falando" ? 0.35 + 0.3 * Math.sin((t - t0) / 140) : fase === "usuario" ? Math.max(nivelAlvo.current, 0.25) : fase === "pensando" ? 0.12 : 0;
      nivelAlvo.current *= 0.9;
      v += (alvo - v) * 0.25;
      orb.current?.style.setProperty("--lvl", Math.max(0, v).toFixed(3));
      f = requestAnimationFrame(laco);
    };
    f = requestAnimationFrame(laco);
    return () => cancelAnimationFrame(f);
  }, []);

  useEffect(() => { desligar.current?.focus({ preventScroll: true }); }, []);

  const hang = useCallback(() => ctl.current?.encerrar(), []);
  useLayer(true, raiz, () => (painelRef.current ? setPainel(false) : hang()), true);

  const tocar = useCallback((t: Toque) => ctl.current?.toque(props.current.tocar(t)), []);
  const liberar = useCallback((c: string) => ctl.current?.toque(props.current.liberar(c)), []);
  const falarTexto = useCallback((t: string) => ctl.current?.digitado(t), []);
  const alternarPainel = () => { setPainel((v) => !v); setNovos(0); };

  const mudo = s.mudo || s.offline;
  const cap = s.legenda;
  const interrompeu = s.interrompeu && s.fase === "usuario";
  const uso = p.gasto;
  const pct = uso && uso.teto > 0 ? Math.min(1, uso.gasto / uso.teto) : 1;
  const nCartoes = cartoes.length;

  // sem a voz do assistente e sem fala (aparelho só com legendas) ou para quem prefere digitar: o campo manda texto no mesmo turno
  const enviarDigitado = (e: React.FormEvent) => { e.preventDefault(); const t = texto.trim(); if (!t) return; setTexto(""); falarTexto(t); };

  return createPortal(
    <div ref={raiz} className={`lig ${legendas ? "" : "nocap"} ${painel ? "cards-on" : ""}`} role="dialog" aria-modal="true" aria-label="Ligação com o assistente" data-testid="ligacao" data-fase={s.fase}
      onKeyDown={(e) => { if ((e.key === "m" || e.key === "M") && !(e.target instanceof HTMLInputElement) && !e.ctrlKey && !e.metaKey && !e.altKey) { e.preventDefault(); ctl.current?.despachar({ t: "mudo", valor: !s.mudo }); } }}>
      <header className="c-top">
        <span className={`c-mic ${mudo ? "mute" : ""}`} data-testid="ligacao-mic" role="status" aria-live="off">
          <i className="dot" /><span>{s.offline || (s.mudo && s.autoMudo) ? "Microfone em pausa" : s.mudo ? "Microfone desativado" : "Microfone aberto"}</span>
        </span>
        <span className="timer num" data-testid="ligacao-timer">{mm(seg)}</span>
        <span className="sp" />
        <span className="route" title="O áudio sai pelo dispositivo padrão do aparelho. Para alterar, conecte o fone ou altere nas configurações do sistema." data-testid="ligacao-rota">
          {rota.tipo === "bt" ? <BluetoothConnected className="ic sm" /> : rota.tipo === "phone" ? <DeviceMobile className="ic sm" /> : <SpeakerHigh className="ic sm" />}
          <span><span className="sr-only">Saída de áudio: </span>{rota.rotulo}</span>
        </span>
      </header>
      {s.offline && <div className="c-banner off" role="status"><WifiSlash className="ic" /><span><b>Sem conexão.</b> A ligação está em pausa e é retomada automaticamente quando a conexão for restabelecida. Nada é perdido.</span></div>}
      {provedor.escuta.tipo === "servidor" && <div className="c-banner nosup" data-testid="ligacao-aviso-servidor"><Info className="ic" /><span><b>Aparelho sem reconhecimento de voz.</b> Usando a transcrição do servidor: um pouco mais lenta, e o áudio não é armazenado.</span></div>}
      {s.erro && !s.offline && <div className="c-banner erro" role="alert" data-testid="ligacao-erro"><Info className="ic" /><span>{s.erro}</span></div>}
      <div className="c-body">
        <div className="c-stage">
          <Orb orbRef={orb} st={orbDe(s.fase)} />
          <div className="c-status" data-testid="ligacao-status" role="status" aria-live="polite">{statusDe(s)}</div>
          <div className={`c-cap ${cap?.quem === "eu" ? "u" : ""}`} role="log" aria-live={s.fase === "usuario" ? "off" : "polite"} data-testid="ligacao-legenda">
            <small>{cap ? (cap.quem === "eu" ? "Você" : "Assistente") : ""}</small>
            <p>{cap?.texto ?? (s.fase === "ouvindo" ? "Microfone ativo." : "")}{cap?.cortada && <span className="cut"> …</span>}</p>
          </div>
          <span className={`bi ${interrompeu ? "on" : ""}`} aria-hidden={!interrompeu}><Microphone className="ic sm" />Você interrompeu</span>
          <form className="digita" onSubmit={enviarDigitado}>
            <input value={texto} onChange={(e) => setTexto(e.target.value)} placeholder="Ou digite aqui" aria-label="Digitar durante a ligação" data-testid="ligacao-digitar" enterKeyHint="send" />
            <button type="submit" className="btn" disabled={!texto.trim() || s.fase === "pensando"}>Enviar</button>
          </form>
        </div>
        <aside className="c-cards" aria-label="Cartões do pedido" aria-hidden={!painel} data-testid="ligacao-cartoes" inert={!painel}>
          <header><ShoppingCart className="ic" />Pedido em andamento<button type="button" className="icon-btn" onClick={() => setPainel(false)} aria-label="Fechar cartões"><X className="ic" /></button></header>
          <div className="cbody">
            <div className="assist">
              {nCartoes === 0 && <div className="vazio">Nenhum item adicionado. Solicite por voz: «cliente Maria», «duas caixas de parafuso».</div>}
              {nCartoes > 0 && (
                <Suspense fallback={null}>
                  <Cartoes cartoes={cartoes} aoToque={tocar} aoFalar={falarTexto} aoCodigo={liberar} ocupado={s.fase === "pensando"} ativo />
                </Suspense>
              )}
            </div>
          </div>
        </aside>
      </div>
      <footer className="c-ctl">
        <button type="button" className="cb" aria-pressed={s.mudo} onClick={() => ctl.current?.despachar({ t: "mudo", valor: !s.mudo })} disabled={s.offline} data-testid="ligacao-mudo" aria-keyshortcuts="M">
          <span className="ci">{s.mudo ? <MicrophoneSlash className="ic" /> : <Microphone className="ic" />}</span>Mudo
        </button>
        <button type="button" className="cb cc" aria-pressed={legendas} onClick={() => setLegendas((v) => !v)} data-testid="ligacao-legendas"><span className="ci"><ClosedCaptioning className="ic" /></span>Legendas</button>
        <button type="button" className="cb cd" aria-pressed={painel} onClick={alternarPainel} data-testid="ligacao-cartoes-botao" aria-label={`Cartões${nCartoes ? `, ${nCartoes}` : ""}`}>
          <span className="ci"><ShoppingCart className="ic" /></span>Cartões<span className={`bdg ${novos > 0 && !painel ? "on" : ""}`} aria-hidden="true">{novos}</span>
        </button>
        <button type="button" className="cb hang" ref={desligar} onClick={hang} data-testid="ligacao-desligar"><span className="ci"><PhoneDisconnect className="ic" weight="fill" /></span>Desligar</button>
      </footer>
      <div className="c-foot">
        {uso && <span>IA hoje {usdDeMicro(uso.gasto)} de {usdDeMicro(uso.teto)}<span className={`meter ${pct >= 1 ? "cheio" : pct >= 0.8 ? "alto" : ""}`} aria-hidden="true"><i style={{ transform: `scaleX(${pct})` }} /></span></span>}
        <span className="priv"><Lock className="ic sm" />Apenas o texto é armazenado</span>
      </div>
    </div>,
    document.body,
  );
}

function Encerrada({ resumo, segundos, aoDeNovo, aoFechar }: { resumo: Resumo; segundos: number; aoDeNovo: () => void; aoFechar: () => void }) {
  const ref = useRef<HTMLDivElement>(null);
  const nav = useNavigate();
  useLayer(true, ref, aoFechar, true);
  const msgs = resumo.turnos * 2;
  return createPortal(
    <div className="lig-fim" ref={ref} role="dialog" aria-modal="true" aria-label="Ligação encerrada" data-testid="ligacao-resumo">
      <div className="endcard">
        <span className="big-ic"><Check className="ic" weight="bold" /></span>
        <h3>Ligação encerrada</h3>
        <p className="sub">Duração {mm(segundos)} · {msgs} {msgs === 1 ? "mensagem" : "mensagens"} no histórico{resumo.interrupcoes ? ` · ${resumo.interrupcoes} ${resumo.interrupcoes === 1 ? "interrupção" : "interrupções"}` : ""}</p>
        <div className="did">
          {resumo.feitos.length === 0 && <div><Info className="ic" /><span>Nenhum pedido foi criado nesta ligação.</span></div>}
          {resumo.feitos.map((f, i) => (
            <div key={i}><Check className="ic" /><span>{f.texto}</span>{f.link && <button type="button" onClick={() => { aoFechar(); void nav({ to: f.link } as never); }}><ArrowRight className="ic sm" />Abrir</button>}</div>
          ))}
        </div>
        <div className="privac"><Lock className="ic" /><span>O áudio foi descartado. Apenas o texto da conversa foi salvo, no histórico do assistente.</span></div>
        <div className="acts">
          <button type="button" className="btn primary" onClick={aoDeNovo} data-testid="ligacao-de-novo"><Phone className="ic" weight="fill" />Iniciar nova ligação</button>
          <button type="button" className="btn" onClick={aoFechar} data-testid="ligacao-voltar">Voltar ao chat</button>
        </div>
      </div>
    </div>,
    document.body,
  );
}

export default function ModoLigacao(p: PropsLigacao) {
  const [etapa, setEtapa] = useState<"voz" | "ligacao" | "fim">("voz");
  const [prefs, setPrefs] = useState<Prefs>(lerPrefs);
  const [fim, setFim] = useState<{ resumo: Resumo; segundos: number } | null>(null);
  const prefsRef = useRef(prefs);
  prefsRef.current = prefs;
  const mudar = (n: Prefs) => { setPrefs(n); gravarPrefs(n); };
  // uma nova ligação cria um provedor novo; a voz vale a escolha do momento
  const provedor = useMemo(() => (etapa === "ligacao" ? provedorDoAparelho(p.transporte, p.servidorLigado, () => prefsRef.current.voz) : null), [etapa, p.transporte, p.servidorLigado]);
  const temEscuta = aparelhoReconheceVoz() || (p.servidorLigado && aparelhoGrava());
  const temFala = typeof window !== "undefined" && "speechSynthesis" in window && typeof SpeechSynthesisUtterance !== "undefined";
  if (etapa === "voz") return <ConhecaAVoz prefs={prefs} aoMudar={mudar} aoIniciar={() => setEtapa("ligacao")} aoFechar={p.aoFechar} temEscuta={temEscuta} temFala={temFala} servidor={p.servidorLigado} />;
  if (etapa === "ligacao" && provedor) return <Chamada p={p} prefs={prefs} provedor={provedor} aoEncerrar={(resumo, segundos) => { setFim({ resumo, segundos }); setEtapa("fim"); }} />;
  if (etapa === "fim" && fim) return <Encerrada resumo={fim.resumo} segundos={fim.segundos} aoDeNovo={() => setEtapa("voz")} aoFechar={p.aoFechar} />;
  return null;
}
