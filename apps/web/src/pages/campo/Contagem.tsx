import { sinalDeLeitura } from "../../lib/sinal-leitura";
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
import { Stepper } from "./Stepper";
import { useModoUI } from "../../shell/modo-ui";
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

const rotuloQtd = (a: Alvo1) => (a.modo === "substituir" ? "Total contado (substitui a contagem anterior)" : a.fator > 1 ? `Quantidade contada (em ${a.sigla || "caixas"}, cada uma com ${qTela(a.fator)})` : "Quantidade contada");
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
        <Empty title="Não foi possível consultar as contagens" text={msgErroLeitura(abertas.error, "Sem conexão e sem contagem salva neste aparelho. Conecte e tente novamente.")} action={<button type="button" className="btn" onClick={() => void abertas.refetch()}>Tentar novamente</button>} />
      </div>
    );
  }
  if (!atual) {
    return (
      <div className="cp-pg" data-testid="contagem-vazio">
        <Empty icon={<Barcode />} title="Nenhuma contagem aberta" text={can("estoque.contagens.gerir") ? "Informe um nome, abra a contagem e leia os códigos dos produtos." : "Solicite à gerência a abertura de uma contagem em Estoque › Contagens."} />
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
  const celular = useModoUI() === "celular";
  const [camPausada, setCamPausada] = useState(false);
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

  const cam = useCamera(!camPausada, (v) => void procurar(v, "camera"), pausado);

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
          setAviso(`Leitura incerta (${r.codigo}). Aproxime e tente novamente.`);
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
        sinalDeLeitura("erro", som);
        setNaoAchou(t);
        if (/^\d{6,}$/.test(t)) setCodigoDesconhecido(t);
        if (origem === "camera") setTexto(t);
        else if (!lerRede().online && !locais.length) setAviso("Sem conexão e sem catálogo neste aparelho: não é possível localizar o produto.");
        return;
      }
      sinalDeLeitura("ok", som);
      if (!porNome) setCodigoDesconhecido("");
      if (achados.length === 1 && !porNome) escolher(achados[0]!, undefined);
      else setCands(achados);
      if (porNome || achados.length > 1) setTexto(t);
    } catch (x) {
      toast(msgErroSimples(x, "Não foi possível buscar o produto."), "erro");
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
      toast("Informe a quantidade contada (zero também é aceito).", "erro");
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
      toast(msgErroSimples(x, "Não foi possível salvar a leitura no aparelho. Tente novamente."), "erro"); // ROB-90: o texto do «aparelho não guardou» vem do erro
      return;
    } finally {
      gravandoRef.current = false;
      setGravando(false);
    }
    sinalDeLeitura("ok", som);
    toast(`Registrado: ${nomeDe(alvo)} · ${l._qtd_tela}`);
    setAlvo(null);
    setQtd("");
    setTexto("");
    setTimeout(() => campoCodigo.current?.focus({ preventScroll: true }), 60);
  }

  async function guardarCodigo() {
    if (!alvo?.codigoNovo) return;
    try {
      await api.call(api.client.POST("/produtos/{id}/embalagens", { params: { path: { id: alvo.item_id } }, body: { nome: "Código adicional", sigla: `CB${Date.now().toString(36).slice(-5).toUpperCase()}`, fator: "1", codigo_barras: alvo.codigoNovo, uso: "ambos" } }));
      toast("Código salvo no produto: nas próximas vezes, basta ler o código.");
      setAlvo({ ...alvo, codigoNovo: undefined });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível salvar o código agora."), "erro");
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
  // produtos com leitura desta pessoa (no sistema ou aguardando envio) e o que falta da rodada cíclica
  // o servidor manda todos os produtos contados; a lista guardada no aparelho antes disso só tem as leituras recentes
  const contados = minhas.data?.contados;
  const lidos = new Set([...(contados ?? historico.map((l) => l.item_id)), ...aguardando.map((i) => (i.corpo as CorpoLeitura).item_id)]);
  const faltamDaRodada = (minhas.data?.rodada ?? []).filter((p) => !lidos.has(p.item_id)).length;
  const somarQtd = (passo: number) => setQtd(quantidadeEditavel(arred(Math.max(0, (parseNum(qtd) || 0) + passo), 3)));
  // sem sinal a faixa «Sem sinal» já explica e o histórico guardado no aparelho segue como sempre; o erro é a falha com sinal e sem nada guardado
  const erroMinhas = rede.online && estadoDaLista(minhas, false) === "erro";
  // sem a resposta (ou só com as 200 leituras recentes, e cheias) não há total a mostrar
  const contagemCompleta = !!minhas.data && !erroMinhas && (!!contados || historico.length < 200);

  return (
    <div className="cp-pg cp-ct" data-testid="contagem">
      <div className="cp-ct-cab">
        <b>{contagem.nome}</b>
        <small>{contagem.area ? `${contagem.area} · ` : ""}contagem nº {contagem.numero} · {contagem.loja_nome}</small>
      </div>
      {!rede.online && (
        <div className="cp-strip w" role="status" data-testid="contagem-sem-sinal">
          <WifiSlash className="ic" />
          <span><b>Sem conexão.</b> {aguardando.length > 0 ? `${aguardando.length} ${aguardando.length === 1 ? "contagem salva" : "contagens salvas"} neste aparelho.` : "A contagem fica salva neste aparelho."} É enviada automaticamente após a reconexão, com o horário de cada leitura.</span>
        </div>
      )}

      {recontar.length > 0 && (
        <div className="cp-aviso" data-testid="contagem-recontar">
          <b><Warning className="ic" /> A gerência solicitou nova contagem</b>
          <div className="cp-aviso-ac">
            {recontar.map((p) => (
              <button key={p.item_id} type="button" className="btn" onClick={() => escolher(dosProdutos([p])[0]!, undefined)}>
                {nomeDe(p)}
              </button>
            ))}
          </div>
        </div>
      )}

      {camPausada ? (
        <p className="cp-nota" role="status">Câmera pausada. Digite o código abaixo ou use um leitor Bluetooth.</p>
      ) : (
        <CameraLeitor cam={cam} dica="Aponte para o código de barras" testidVideo="contagem-video" testidSemCamera="contagem-sem-camera" aviso="Digite o código abaixo ou use um leitor Bluetooth (ele funciona como teclado)." />
      )}

      {celular && (contagemCompleta || !cam.semCamera) && (
        <div className="cp-ct-andamento" data-testid="contagem-andamento">
          {contagemCompleta && (
            <p>
              <b className="num">Itens contados: {lidos.size}</b>
              {faltamDaRodada > 0 && <small>{faltamDaRodada} {faltamDaRodada === 1 ? "produto" : "produtos"} da rodada por contar</small>}
            </p>
          )}
          {!cam.semCamera && <button type="button" className="btn" onClick={() => setCamPausada(!camPausada)}>{camPausada ? "Retomar câmera" : "Pausar câmera"}</button>}
        </div>
      )}

      <form className="cp-lc-manual" onSubmit={(e) => (e.preventDefault(), void procurar(texto, "manual"))}>
        <label className="cp-busca">
          <Barcode className="ic" />
          <input ref={campoCodigo} value={texto} onChange={(e) => setTexto(e.target.value)} enterKeyHint="search" autoComplete="off" autoCapitalize="none" spellCheck={false} placeholder="Código ou nome do produto" aria-label="Código ou nome do produto" data-testid="contagem-codigo" />
        </label>
        <button type="submit" className="btn primary cp-lc-ok" disabled={!texto.trim() || ocupado} data-testid="contagem-buscar">Buscar</button>
        <button type="button" className={`cp-ib cp-ct-som`} aria-pressed={som} aria-label={som ? "Som ativado" : "Som desativado"} onClick={() => setSom(!som)}>
          {som ? <SpeakerHigh className="ic" /> : <SpeakerSlash className="ic" />}
        </button>
      </form>
      <p className="cp-lc-status" role="status" aria-live="polite" data-testid="contagem-status">
        {aviso}
        {naoAchou && !aviso && <>Não encontramos «{naoAchou}». Digite parte do nome do produto e toque em Buscar.</>}
      </p>

      {cands && (
        <section className="cp-lc-qual" data-testid="contagem-opcoes" aria-label="Seleção do produto">
          <h3>Seleção do produto</h3>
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
            <FotoProduto id={alvo.foto_id} w={96} className="cp-foto-mini" />
            <div className="cp-ct-lido-tx">
              <b data-testid="contagem-lido-nome">{nomeDe(alvo)}</b>
              <small><span className="mono">{alvo.codigo}</span>{alvo.unidade ? ` · ${alvo.unidade}` : ""}{alvo.localizacao ? ` · ${alvo.localizacao}` : ""}</small>
            </div>
            <button type="button" className="cp-ib" aria-label="Outro produto" onClick={() => (setAlvo(null), setQtd(""))}><X className="ic" aria-hidden="true" /></button>
          </div>
          {celular ? (
            <div className="cp-ct-qtd">
              <span>{rotuloQtd(alvo)}</span>
              <Stepper
                nome={nomeDe(alvo)}
                valor={parseNum(qtd) || 0}
                onMenos={() => somarQtd(-1)}
                onMais={() => somarQtd(1)}
                campo={{ rotulo: "Quantidade contada", texto: qtd, aoDigitar: setQtd, testid: "contagem-qtd", inputRef: campoQtd }}
              />
            </div>
          ) : (
            <label className="cp-ct-qtd">
              <span>{rotuloQtd(alvo)}</span>
              <input ref={campoQtd} value={qtd} onChange={(e) => setQtd(e.target.value)} inputMode="decimal" autoComplete="off" placeholder="0" aria-label="Quantidade contada" data-testid="contagem-qtd" />
            </label>
          )}
          {alvo.codigoNovo && can("itens.produtos.editar") && (
            <button type="button" className="btn ghost" onClick={() => void guardarCodigo()} data-testid="contagem-guardar-codigo">Salvar o código {alvo.codigoNovo} neste produto</button>
          )}
          <button type="submit" className="btn primary lg" disabled={gravando} data-testid="contagem-gravar"><Check className="ic" />Salvar e ler o próximo</button>
        </form>
      )}

      <section className="cp-ct-hist" aria-label="Seus produtos contados">
        <h2>Quantidade contada · {contagem.loja_nome}</h2>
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
                      {recusada ? <span className="cp-ct-pend bad"><Warning className="ic" />Não foi aceita: {i.erro ?? "o sistema recusou"}</span> : <span className="cp-ct-pend"><ClockCountdown className="ic" />{rede.online ? "enviando…" : "aguardando conexão"}</span>}
                    </small>
                  </span>
                  {recusada && (
                    <span className="cp-ct-ac">
                      <button type="button" className="btn sm" onClick={() => void reenviar(i.id)}><ArrowsClockwise className="ic" />Tentar novamente</button>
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
                  <small>{hora(l.lida_em)} · {l.modo === "substituir" ? "total " : ""}{qTela(l.quantidade)} · quantidade contada: {qTela(l.meu_total)} no total</small>
                </span>
                <button type="button" className="btn sm" aria-label={`Corrigir ${l.nome}`} onClick={() => escolher({ item_id: l.item_id, nome: l.nome, variacao: "", unidade: "", codigo: "", fator: 1, sigla: "" }, { qtd: quantidadeEditavel(l.meu_total), modo: "substituir" })}>
                  <PencilSimple className="ic" />Corrigir
                </button>
              </li>
            ))}
          </ul>
        ) : erroMinhas ? (
          <ErroCarregar q={minhas} oque="a contagem já registrada" />
        ) : (
          <p className="cp-nota" role="status">{minhas.isLoading ? "Carregando…" : "Nenhum produto contado. Leia o primeiro código."}</p>
        )}
      </section>
    </div>
  );
}
