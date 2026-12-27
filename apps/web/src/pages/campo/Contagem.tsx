import { vibrar } from "../../lib/midia";
import { msgErroSimples, msgErroLeitura } from "../../lib/erro";
import { type Schemas } from "@nitrous/api-client";
import { ArrowsClockwise, Barcode, Check, CaretRight, ClockCountdown, PencilSimple, Plus, SpeakerHigh, SpeakerSlash, Warning, WifiSlash, X } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useState } from "react";
import { casarCodigo, extrairCodigo, type Alvo } from "../../lib/codigo-produto";
import { colecao, escopoDe, type Escopo } from "../../lib/offline/armazem";
import { itensEmMemoria } from "../../lib/offline/catalogo";
import { avisarFalhaDaSubida } from "../../lib/offline/envio";
import { filaCampo } from "../../lib/offline/fila";
import { comCache } from "../../lib/offline/leituras";
import { ehErroDeRede, lerRede, marcarFalha, marcarOk, useRede } from "../../lib/offline/rede";
import { api, useCan, useMe } from "../../lib/session";
import { Empty, Spinner, useToast } from "../../ui/ui";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { consultarCatalogoLocal } from "./catalogo-local";
import { doContagem, enfileirarLeitura, gravarEscolha, lerEscolha, type CorpoLeitura } from "./contagem-fila";
import { subirFilaDoCampo, useFila } from "./fila-campo";
import { CameraLeitor } from "./CameraLeitor";
import { FotoProduto } from "../../ui/FotoProduto";
import { useCamera } from "./useCamera";
import "./contagem.css";
import { arred, numeroAte, parseNum, quantidadeEditavel } from "../../lib/numeros";
import { fmtData, fmtHora } from "../../lib/datas";

// Contagem de estoque no celular (LX-08): bipa o produto, informa quanto contou e segue. A contagem é CEGA: esta tela nunca mostra (nem recebe) o saldo
// do sistema; quem vê a diferença é a gerência, em Estoque › Contagens. Cada leitura entra na fila do aparelho e sobe sozinha, com sinal ou sem.

type Item = Schemas["CampoItem"];
type Aberta = Schemas["ContagemAberta"];
type Produto = Schemas["ContagemProduto"];

/** O que a tela precisa de um produto para contar: já é a folha (variação), nunca o produto «pai». */
type Cand = { item_id: string; nome: string; variacao: string; unidade: string; codigo: string; fator: number; sigla: string; localizacao?: string; foto_id?: string | null };
type Alvo1 = Cand & { modo: "somar" | "substituir"; lido_em: string; anterior?: string; codigoNovo?: string };

const nomeDe = (c: Pick<Cand, "nome" | "variacao">) => (c.variacao ? `${c.nome} ${c.variacao}` : c.nome);
const dosProdutos = (l: Produto[]): Cand[] => l.map((p) => ({ item_id: p.item_id, nome: p.nome, variacao: p.variacao, unidade: p.unidade, codigo: p.codigo_barras || p.codigo, fator: Number(p.fator) || 1, sigla: p.embalagem_sigla, localizacao: p.localizacao, foto_id: p.foto_id }));

/** Casamento no catálogo do aparelho → o que dá para contar (variações no lugar do produto «pai»; serviço e kit ficam de fora). */
function dosAlvos(alvos: Alvo<Item>[]): Cand[] {
  const out: Cand[] = [];
  for (const { item, variacao, embalagem } of alvos) {
    if (item.tipo === "servico" || item.composicao) continue;
    const fator = Number(embalagem?.fator) || 1;
    const sigla = embalagem?.sigla ?? "";
    if (item.possui_variacoes && !variacao) for (const v of item.variacoes) out.push({ item_id: v.item_id, nome: item.nome, variacao: v.variacao, unidade: item.unidade, codigo: v.codigo, fator, sigla, foto_id: item.foto_id });
    else out.push({ item_id: variacao?.item_id ?? item.id, nome: item.nome, variacao: variacao?.variacao ?? "", unidade: item.unidade, codigo: variacao?.codigo ?? item.codigo_barras ?? item.codigo, fator, sigla, foto_id: item.foto_id });
  }
  return out;
}

function feedback(tipo: "ok" | "erro", som: boolean) {
  try {
    vibrar(tipo);
  } catch {
    // melhor-esforço: sem vibração
  }
  if (!som) return;
  try {
    const ctx = new AudioContext();
    const osc = ctx.createOscillator();
    const ganho = ctx.createGain();
    osc.frequency.value = tipo === "ok" ? 1040 : 220;
    ganho.gain.value = 0.08;
    osc.connect(ganho).connect(ctx.destination);
    osc.start();
    osc.stop(ctx.currentTime + (tipo === "ok" ? 0.09 : 0.18));
    osc.onended = () => void ctx.close();
  } catch {
    // melhor-esforço: sem áudio
  }
}

const hora = (iso: string) => fmtHora(iso);
const qTela = (n: number | string) => numeroAte(Number(n), 3);

export function CampoContagem() {
  const { data: me } = useMe();
  const escopo = escopoDe(me!);
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const [escolhida, setEscolhida] = useState(() => lerEscolha(escopo));
  const [nome, setNome] = useState("");
  const [abrindo, setAbrindo] = useState(false);
  const abertas = useQuery({
    queryKey: ["campo", "contagens-abertas", escopo.loja_id],
    queryFn: () => comCache<Aberta[]>(escopo, "contagens-abertas", () => api.call(api.client.GET("/contagens/abertas", { params: { query: { loja_id: escopo.loja_id } } }))),
    refetchInterval: 60_000,
  });
  const lista = abertas.data ?? [];
  const atual = lista.find((c) => c.id === escolhida) ?? lista[0];

  const abrir = async () => {
    setAbrindo(true);
    try {
      const c = await api.call(api.client.POST("/contagens", { body: { nome: nome.trim() || `Contagem de ${fmtData(new Date())}` } }));
      gravarEscolha(escopo, c.id);
      setEscolhida(c.id);
      setNome("");
      await qc.invalidateQueries({ queryKey: ["campo", "contagens-abertas"] });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível abrir a contagem agora."), "erro");
    } finally {
      setAbrindo(false);
    }
  };

  if (abertas.isLoading) return <div className="cp-centro"><Spinner /></div>;
  if (abertas.isError) {
    return (
      <div className="cp-pg">
        <Empty title="Não deu para ver as contagens" text={msgErroLeitura(abertas.error, "Sem sinal e sem contagem guardada neste aparelho. Conecte e tente de novo.")} action={<button type="button" className="btn" onClick={() => void abertas.refetch()}>Tentar de novo</button>} />
      </div>
    );
  }
  if (!atual) {
    return (
      <div className="cp-pg" data-testid="contagem-vazio">
        <Empty icon={<Barcode />} title="Nenhuma contagem aberta" text={can("estoque.contagens.gerir") ? "Dê um nome e abra a contagem; depois é só bipar os produtos." : "Peça à gerência para abrir uma contagem em Estoque › Contagens."} />
        {can("estoque.contagens.gerir") && (
          <form className="cp-ct-abrir" onSubmit={(e) => (e.preventDefault(), void abrir())}>
            <label className="cp-busca">
              <input value={nome} onChange={(e) => setNome(e.target.value)} placeholder="Nome da contagem (ex.: Corredor 1)" aria-label="Nome da contagem" maxLength={80} data-testid="contagem-nome" />
            </label>
            <button type="submit" className="btn primary" disabled={abrindo} data-testid="contagem-abrir"><Plus className="ic" />Abrir contagem</button>
          </form>
        )}
      </div>
    );
  }
  return (
    <>
      {lista.length > 1 && (
        <div className="cp-ct-seg cp-pg" role="group" aria-label="Contagem">
          {lista.map((c) => (
            <button key={c.id} type="button" className={`cp-chip ${c.id === atual.id ? "on" : ""}`} aria-pressed={c.id === atual.id} onClick={() => (gravarEscolha(escopo, c.id), setEscolhida(c.id))}>
              {c.nome}
            </button>
          ))}
        </div>
      )}
      <Sessao key={atual.id} contagem={atual} escopo={escopo} />
    </>
  );
}

function Sessao({ contagem, escopo }: { contagem: Aberta; escopo: Escopo }) {
  const toast = useToast();
  const can = useCan();
  const qc = useQueryClient();
  const rede = useRede();
  const fila = useFila(escopo);
  const pendentes = useMemo(() => doContagem(fila, contagem.id), [fila, contagem.id]);
  const [texto, setTexto] = useState("");
  const [cands, setCands] = useState<Cand[] | null>(null);
  const [alvo, setAlvo] = useState<Alvo1 | null>(null);
  const [qtd, setQtd] = useState("");
  const [aviso, setAviso] = useState("");
  const [naoAchou, setNaoAchou] = useState("");
  const [codigoDesconhecido, setCodigoDesconhecido] = useState("");
  const [som, setSom] = useState(true);
  const [ocupado, setOcupado] = useState(false);
  const pausado = useRef(false);
  const ocupadoRef = useRef(false);
  const gravandoRef = useRef(false);
  const [gravando, setGravando] = useState(false);
  const campoQtd = useRef<HTMLInputElement>(null);
  const campoCodigo = useRef<HTMLInputElement>(null);
  pausado.current = !!alvo || !!cands;

  const minhas = useQuery({
    queryKey: ["campo", "contagem", contagem.id, "minhas"],
    queryFn: () => comCache<Schemas["ContagemMinhas"]>(escopo, `contagem-minhas:${contagem.id}`, () => api.call(api.client.GET("/contagens/{id}/minhas", { params: { path: { id: contagem.id } } }))),
    refetchInterval: 30_000,
  });
  // a leitura que acabou de subir sai da fila: atualiza o histórico do servidor
  const antes = useRef(pendentes.length);
  useEffect(() => {
    if (pendentes.length < antes.current) void qc.invalidateQueries({ queryKey: ["campo", "contagem", contagem.id] });
    antes.current = pendentes.length;
  }, [pendentes.length, qc, contagem.id]);

  const cam = useCamera(true, (v) => void procurar(v, "camera"), pausado);

  async function buscarProduto(p: { codigo?: string; q?: string }): Promise<Cand[]> {
    const cache = colecao<Cand[]>("meta", escopo);
    const chave = `contagem-produto:${p.codigo ? "codigo:" + p.codigo : "nome:" + p.q}`;
    if (!lerRede().online) return (await cache.ler(chave)) ?? [];
    try {
      const r = await api.call(api.client.GET("/contagens/{id}/produto", { params: { path: { id: contagem.id }, query: p } }));
      marcarOk();
      const achados = dosProdutos(r);
      await cache.gravar(chave, achados).catch(() => undefined); // melhor-esforço: cache da consulta para a próxima vez sem sinal; o resultado desta já vai para a tela
      return achados;
    } catch (e) {
      if (!ehErroDeRede(e)) throw e;
      marcarFalha();
      return (await cache.ler(chave)) ?? [];
    }
  }

  async function procurar(bruto: string, origem: "camera" | "manual") {
    const t = bruto.trim();
    if (!t || ocupadoRef.current) return;
    if (origem === "camera" && pausado.current) return;
    ocupadoRef.current = true;
    setOcupado(true);
    setAviso("");
    setNaoAchou("");
    try {
      const locais = await itensEmMemoria(escopo);
      let achados: Cand[] = [];
      if (locais.length) {
        const r = casarCodigo(t, locais);
        if (r.resultado === "invalido" && origem === "camera") {
          setAviso(`Leitura incerta (${r.codigo}). Aproxime e tente de novo.`);
          return;
        }
        achados = dosAlvos(r.candidatos);
      }
      if (!achados.length) achados = await buscarProduto({ codigo: extrairCodigo(t) });
      // código que ninguém tem: tenta o texto como nome (só quando a pessoa digitou)
      let porNome = false;
      if (!achados.length && origem === "manual") {
        porNome = true;
        // melhor-esforço: o servidor é consultado na linha de baixo
        const loc = await consultarCatalogoLocal(escopo, { q: t, per_page: 20 }).catch(() => null);
        if (loc?.items.length) achados = dosAlvos(loc.items.map((item) => ({ item, via: "exato" as const })));
        else achados = await buscarProduto({ q: t });
      }
      if (!achados.length) {
        feedback("erro", som);
        setNaoAchou(t);
        if (/^\d{6,}$/.test(t)) setCodigoDesconhecido(t);
        if (origem === "camera") setTexto(t);
        else if (!lerRede().online && !locais.length) setAviso("Sem sinal e sem catálogo neste aparelho: não dá para achar o produto.");
        return;
      }
      feedback("ok", som);
      if (!porNome) setCodigoDesconhecido("");
      if (achados.length === 1 && !porNome) escolher(achados[0]!, undefined);
      else setCands(achados);
      if (porNome || achados.length > 1) setTexto(t);
    } catch (x) {
      toast(msgErroSimples(x, "Não foi possível procurar o produto."), "erro");
    } finally {
      ocupadoRef.current = false;
      setOcupado(false);
    }
  }

  function escolher(c: Cand, ant?: { qtd: string; modo: "somar" | "substituir" }, codigoNovo?: string) {
    setCands(null);
    setNaoAchou("");
    setCodigoDesconhecido("");
    setAlvo({ ...c, modo: ant?.modo ?? "somar", lido_em: new Date().toISOString(), anterior: ant?.qtd, codigoNovo });
    setQtd(ant?.qtd ?? "");
    setTimeout(() => campoQtd.current?.focus({ preventScroll: true }), 60);
  }

  async function gravar() {
    if (!alvo || gravandoRef.current) return;
    const n = parseNum(qtd);
    if (!qtd.trim() || !Number.isFinite(n) || n < 0) {
      toast("Informe quanto você contou (zero também vale).", "erro");
      campoQtd.current?.focus();
      return;
    }
    const total = n * alvo.fator;
    const l: Omit<CorpoLeitura, "chave"> = { contagem_id: contagem.id, item_id: alvo.item_id, quantidade: String(arred(total, 3)), modo: alvo.modo, lida_em: alvo.lido_em, _nome: nomeDe(alvo), _qtd_tela: alvo.fator > 1 ? `${qTela(n)} ${alvo.sigla || "cx"} (${qTela(total)})` : qTela(n) };
    gravandoRef.current = true;
    setGravando(true);
    try {
      await enfileirarLeitura(escopo, l);
    } catch (x) {
      toast(msgErroSimples(x, "Não foi possível guardar a leitura no aparelho. Tente novamente."), "erro"); // ROB-90: o texto do «aparelho não guardou» vem do erro
      return;
    } finally {
      gravandoRef.current = false;
      setGravando(false);
    }
    feedback("ok", som);
    toast(`Gravado: ${nomeDe(alvo)} · ${l._qtd_tela}`);
    setAlvo(null);
    setQtd("");
    setTexto("");
    setTimeout(() => campoCodigo.current?.focus({ preventScroll: true }), 60);
  }

  async function guardarCodigo() {
    if (!alvo?.codigoNovo) return;
    try {
      await api.call(api.client.POST("/produtos/{id}/embalagens", { params: { path: { id: alvo.item_id } }, body: { nome: "Código adicional", sigla: `CB${Date.now().toString(36).slice(-5).toUpperCase()}`, fator: "1", codigo_barras: alvo.codigoNovo, uso: "ambos" } }));
      toast("Código guardado no produto: da próxima vez é só bipar.");
      setAlvo({ ...alvo, codigoNovo: undefined });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível guardar o código agora."), "erro");
    }
  }

  const descartar = async (id: string) => {
    await filaCampo(escopo).descartar(id);
  };
  const reenviar = async (id: string) => {
    await filaCampo(escopo).reenviar(id);
    void subirFilaDoCampo(escopo).catch((x) => avisarFalhaDaSubida(x, toast)); // ROB-104: com o enviador do campo (sem ele a leitura subia como HTTP cru)
  };

  const historico = minhas.data?.leituras ?? [];
  const recontar = minhas.data?.recontar ?? [];
  const aguardando = pendentes.filter((i) => i.estado === "pendente");
  const recusadas = pendentes.filter((i) => i.estado === "revisao");
  // sem sinal a faixa «Sem sinal» já explica e o histórico guardado no aparelho segue como sempre; o erro é a falha com sinal e sem nada guardado
  const erroMinhas = rede.online && estadoDaLista(minhas, false) === "erro";

  return (
    <div className="cp-pg cp-ct" data-testid="contagem">
      <div className="cp-ct-cab">
        <b>{contagem.nome}</b>
        <small>{contagem.area ? `${contagem.area} · ` : ""}contagem nº {contagem.numero} · {contagem.loja_nome}</small>
      </div>
      {!rede.online && (
        <div className="cp-strip w" role="status" data-testid="contagem-sem-sinal">
          <WifiSlash className="ic" />
          <span><b>Sem sinal.</b> {aguardando.length > 0 ? `${aguardando.length} ${aguardando.length === 1 ? "contagem guardada" : "contagens guardadas"} neste aparelho.` : "O que você contar fica guardado neste aparelho."} Sobe sozinho quando o sinal voltar, com a hora de cada bip.</span>
        </div>
      )}

      {recontar.length > 0 && (
        <div className="cp-aviso" data-testid="contagem-recontar">
          <b><Warning className="ic" /> A gerência pediu para contar de novo</b>
          <div className="cp-aviso-ac">
            {recontar.map((p) => (
              <button key={p.item_id} type="button" className="btn" onClick={() => escolher(dosProdutos([p])[0]!, undefined)}>
                {nomeDe(p)}
              </button>
            ))}
          </div>
        </div>
      )}

      <CameraLeitor cam={cam} dica="Aponte para o código de barras" testidVideo="contagem-video" testidSemCamera="contagem-sem-camera" aviso="Digite o código abaixo ou use um leitor Bluetooth (ele funciona como teclado)." />

      <form className="cp-lc-manual" onSubmit={(e) => (e.preventDefault(), void procurar(texto, "manual"))}>
        <label className="cp-busca">
          <Barcode className="ic" />
          <input ref={campoCodigo} value={texto} onChange={(e) => setTexto(e.target.value)} enterKeyHint="search" autoComplete="off" autoCapitalize="none" spellCheck={false} placeholder="Código ou nome do produto" aria-label="Código ou nome do produto" data-testid="contagem-codigo" />
        </label>
        <button type="submit" className="btn primary cp-lc-ok" disabled={!texto.trim() || ocupado} data-testid="contagem-buscar">Buscar</button>
        <button type="button" className={`cp-ib cp-ct-som`} aria-pressed={som} aria-label={som ? "Som ligado" : "Som desligado"} onClick={() => setSom(!som)}>
          {som ? <SpeakerHigh className="ic" /> : <SpeakerSlash className="ic" />}
        </button>
      </form>
      <p className="cp-lc-status" role="status" aria-live="polite" data-testid="contagem-status">
        {aviso}
        {naoAchou && !aviso && <>Não achamos «{naoAchou}». Digite parte do nome do produto e toque em Buscar.</>}
      </p>

      {cands && (
        <section className="cp-lc-qual" data-testid="contagem-opcoes" aria-label="Qual destes?">
          <h3>Qual destes?</h3>
          <ul>
            {cands.map((c) => (
              <li key={c.item_id + c.sigla}>
                <button type="button" className="cp-lc-opt" onClick={() => escolher(c, undefined, codigoDesconhecido || undefined)} data-testid="contagem-opcao">
                  <FotoProduto id={c.foto_id} w={96} className="cp-foto-mini" />
                  <span className="cp-lc-opt-tx">
                    <b>{nomeDe(c)}</b>
                    <small><span className="mono">{c.codigo}</span>{c.unidade ? ` · ${c.unidade}` : ""}{c.fator > 1 ? ` · ${c.sigla || "cx"} com ${qTela(c.fator)}` : ""}{c.localizacao ? ` · ${c.localizacao}` : ""}</small>
                  </span>
                  <CaretRight className="ic" />
                </button>
              </li>
            ))}
          </ul>
          <button type="button" className="btn" onClick={() => setCands(null)}>Voltar</button>
        </section>
      )}

      {alvo && (
        <form className="cp-ct-lido" onSubmit={(e) => (e.preventDefault(), void gravar())} data-testid="contagem-lido">
          <div className="cp-ct-lido-tp">
            <div className="cp-ct-lido-tx">
              <b data-testid="contagem-lido-nome">{nomeDe(alvo)}</b>
              <small><span className="mono">{alvo.codigo}</span>{alvo.unidade ? ` · ${alvo.unidade}` : ""}{alvo.localizacao ? ` · ${alvo.localizacao}` : ""}</small>
            </div>
            <button type="button" className="cp-ib" aria-label="Outro produto" onClick={() => (setAlvo(null), setQtd(""))}><X className="ic" aria-hidden="true" /></button>
          </div>
          <label className="cp-ct-qtd">
            <span>{alvo.modo === "substituir" ? "Total contado (troca o que você já contou)" : alvo.fator > 1 ? `Contei (em ${alvo.sigla || "caixas"}, cada uma com ${qTela(alvo.fator)})` : "Contei"}</span>
            <input ref={campoQtd} value={qtd} onChange={(e) => setQtd(e.target.value)} inputMode="decimal" autoComplete="off" placeholder="0" aria-label="Quantidade contada" data-testid="contagem-qtd" />
          </label>
          {alvo.codigoNovo && can("itens.produtos.editar") && (
            <button type="button" className="btn ghost" onClick={() => void guardarCodigo()} data-testid="contagem-guardar-codigo">Guardar o código {alvo.codigoNovo} neste produto</button>
          )}
          <button type="submit" className="btn primary lg" disabled={gravando} data-testid="contagem-gravar"><Check className="ic" />Gravar e bipar o próximo</button>
        </form>
      )}

      <section className="cp-ct-hist" aria-label="Seus produtos contados">
        <h2>Você contou · {contagem.loja_nome}</h2>
        {(aguardando.length > 0 || recusadas.length > 0 || historico.length > 0) ? (
          <ul className="cp-lista">
            {[...pendentes].reverse().map((i) => {
              const c = i.corpo as CorpoLeitura;
              const recusada = i.estado === "revisao";
              return (
                <li key={i.id} className={`cp-ct-r ${recusada ? "bad" : ""}`} data-testid={recusada ? "contagem-recusada" : "contagem-espera"}>
                  <span className="cp-ct-r-tx">
                    <b>{c._nome}</b>
                    <small>
                      {hora(c.lida_em)} · {c.modo === "substituir" ? "total " : ""}{c._qtd_tela}
                      {" · "}
                      {recusada ? <span className="cp-ct-pend bad"><Warning className="ic" />Não foi aceita: {i.erro ?? "o sistema recusou"}</span> : <span className="cp-ct-pend"><ClockCountdown className="ic" />{rede.online ? "enviando…" : "espera o sinal"}</span>}
                    </small>
                  </span>
                  {recusada && (
                    <span className="cp-ct-ac">
                      <button type="button" className="btn sm" onClick={() => void reenviar(i.id)}><ArrowsClockwise className="ic" />Tentar de novo</button>
                      <button type="button" className="btn sm ghost" onClick={() => void descartar(i.id)}>Descartar</button>
                    </span>
                  )}
                </li>
              );
            })}
            {historico.map((l) => (
              <li key={l.id} className="cp-ct-r" data-testid="contagem-hist-item">
                <FotoProduto id={l.foto_id} w={96} className="cp-foto-mini" />
                <span className="cp-ct-r-tx">
                  <b>{l.nome}</b>
                  <small>{hora(l.lida_em)} · {l.modo === "substituir" ? "total " : ""}{qTela(l.quantidade)} · você contou {qTela(l.meu_total)} no total</small>
                </span>
                <button type="button" className="btn sm" aria-label={`Corrigir ${l.nome}`} onClick={() => escolher({ item_id: l.item_id, nome: l.nome, variacao: "", unidade: "", codigo: "", fator: 1, sigla: "" }, { qtd: quantidadeEditavel(l.meu_total), modo: "substituir" })}>
                  <PencilSimple className="ic" />Corrigir
                </button>
              </li>
            ))}
          </ul>
        ) : erroMinhas ? (
          <ErroCarregar q={minhas} oque="o que você já contou" />
        ) : (
          <p className="cp-nota" role="status">{minhas.isLoading ? "Carregando…" : "Nada contado ainda. Bipe o primeiro produto."}</p>
        )}
      </section>
    </div>
  );
}
