import { vibrar } from "../../lib/midia";
import { hojeISO } from "../../lib/datas";
import { saldoVendavel } from "./alternativas-regras";
import type { Schemas } from "@nitrous/api-client";
import { ArrowUUpLeft, Barcode, CaretRight, SpeakerHigh, SpeakerSlash, Stack } from "@phosphor-icons/react";
import { useEffect, useRef, useState } from "react";
import { casarCodigo, extrairCodigo, type Alvo } from "../../lib/codigo-produto";
import { escopoDe } from "../../lib/offline/armazem";
import { itensEmMemoria } from "../../lib/offline/catalogo";
import { useMe } from "../../lib/session";
import { Sheet, useToast } from "../../ui/ui";
import { consultarCatalogo } from "./catalogo-local";
import { precoPadrao, useCarrinho } from "./carrinho";
import { CameraLeitor } from "./CameraLeitor";
import "./camera-leitor.css";
import { useCamera, type FaseCamera } from "./useCamera";
import { FolhaProduto } from "./FolhaProduto";
import { FotoProduto } from "./Foto";
import { PrecoProduto } from "./Promo";
import { useRegrasCampo } from "./regras";
import { arred, numeroEntre, qtd as qtdTexto } from "../../lib/numeros";
import { gravar, ler } from "../../lib/armazenamento";

type Item = Schemas["CampoItem"];
type Lido = { chave: number; nome: string; somou: boolean; desfazer: () => void };

const PREF_CONTINUO = "nitrous:leitor-continuo";
const PREF_SOM = "nitrous:leitor-som";
const lerPref = (k: string, padrao: boolean) => {
  const v = ler("local", k);
  return v === null ? padrao : v === "1";
};
// sem armazenamento: vale só por esta abertura
const gravarPref = (k: string, v: boolean) => gravar("local", k, v ? "1" : "0");

// o que dizer, por fase, quando a câmera não abre (o título vem do CameraLeitor)
const AVISO_SEM_CAMERA: Record<Exclude<FaseCamera, "iniciando" | "lendo">, string> = {
  negada: "Toque no cadeado ao lado do endereço, abra «Permissões», permita a câmera e toque em «Tentar de novo». Enquanto isso, digite o código abaixo.",
  inseguro: "Abra o sistema pelo endereço https. Enquanto isso, digite o código abaixo.",
  "sem-camera": "Digite o código abaixo ou use um leitor Bluetooth.",
  erro: "Tente de novo ou digite o código abaixo.",
};

let audio: AudioContext | null = null;
/** Sinal curto: agudo ao ler, grave ao errar. O som respeita o interruptor; a vibração respeita «reduzir movimento». */
function feedback(tipo: "ok" | "erro", som: boolean) {
  try {
    vibrar(tipo);
  } catch {
    // melhor-esforço: sem vibração
  }
  if (!som) return;
  try {
    audio ??= new AudioContext();
    void audio.resume();
    const osc = audio.createOscillator();
    const ganho = audio.createGain();
    osc.frequency.value = tipo === "ok" ? 1040 : 220;
    ganho.gain.value = 0.08;
    osc.connect(ganho).connect(audio.destination);
    osc.start();
    osc.stop(audio.currentTime + (tipo === "ok" ? 0.09 : 0.18));
  } catch {
    // melhor-esforço: sem áudio
  }
}

/**
 * Leitor de código pela câmera (VC-09, e do estoque no LX-08): lê EAN/UPC/ITF-14/Code 128/QR, casa com o catálogo do aparelho
 * (`casarCodigo`, funciona sem sinal) e soma ao pedido. Código em mais de um produto pergunta qual; código que não existe leva
 * a busca do catálogo já preenchida. Câmera negada, sem câmera ou sem HTTPS: o mesmo campo de digitar (e o leitor Bluetooth, que é teclado).
 */
/**
 * Entregas (LX-07): com `separacao`, o mesmo leitor serve para separar a carga. Cada código lido vai para `aoLer`, que devolve se
 * achou a linha e o que dizer («Desinfetante 2 L · Eucalipto +1 (11 de 18)»); a câmera continua aberta, sem pergunta nem pedido.
 */
export type LeitorSeparacao = { titulo: string; aoLer: (codigo: string) => { ok: boolean; texto: string } | Promise<{ ok: boolean; texto: string }> };

export function LeitorCodigo({ aberto, onFechar, onNaoAchou, separacao }: { aberto: boolean; onFechar: () => void; onNaoAchou: (codigo: string) => void; separacao?: LeitorSeparacao }) {
  return (
    <Sheet open={aberto} onClose={onFechar} title={separacao?.titulo ?? "Ler código"}>
      <Corpo onFechar={onFechar} onNaoAchou={onNaoAchou} separacao={separacao} />
    </Sheet>
  );
}

function Corpo({ onFechar, onNaoAchou, separacao }: { onFechar: () => void; onNaoAchou: (codigo: string) => void; separacao?: LeitorSeparacao }) {
  const toast = useToast();
  const carrinho = useCarrinho();
  const { data: me } = useMe();
  const { promos } = useRegrasCampo();
  const escopo = escopoDe(me!);
  const [continuo, setContinuo] = useState(() => lerPref(PREF_CONTINUO, false));
  const [som, setSom] = useState(() => lerPref(PREF_SOM, true));
  const [aviso, setAviso] = useState("");
  const [naoAchado, setNaoAchado] = useState("");
  const [pergunta, setPergunta] = useState<{ codigo: string; opcoes: Alvo<Item>[] } | null>(null);
  const [folha, setFolha] = useState<Item | null>(null);
  const [lidos, setLidos] = useState<Lido[]>([]);
  const [manual, setManual] = useState("");

  const itens = useRef<Item[]>([]);
  const pausado = useRef(false);
  const ocupado = useRef(false);
  const ultimo = useRef({ c: "", t: 0 });
  const sequencia = useRef(0);

  // o catálogo do aparelho (IndexedDB): é com ele que o leitor casa o código, com ou sem sinal
  useEffect(() => {
    let vivo = true;
    void itensEmMemoria(escopo).then((l) => {
      if (vivo) itens.current = l;
    });
    return () => {
      vivo = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- relê só ao trocar de usuário ou de loja; o objeto escopo muda a cada render
  }, [escopo.user_id, escopo.loja_id]);

  async function escolher(alvo: Alvo<Item>) {
    const { item, variacao } = alvo;
    // produto com variação e o código é o do produto, não de uma variação: a folha pergunta qual
    if (item.possui_variacoes && !variacao) {
      pausado.current = true;
      setPergunta(null);
      setFolha(item);
      return;
    }
    if (!carrinho.carregado) {
      toast("O pedido ainda está abrindo. Tente de novo.", "erro");
      return;
    }
    // OE-10: o código da caixa traz o produto com a quantidade da caixa (o fator), na unidade do catálogo
    // A caixa com preço próprio (R$ 20,50) entra pelo preço dela por unidade (÷ fator, em 4 casas, a precisão do pedido); sem preço
    // próprio vale o da tabela × fator, que é o que a venda do computador faz.
    const fatorCx = Number(alvo.embalagem?.fator) || 1;
    const precoCx = Number(alvo.embalagem?.preco) || 0;
    const valorUnit = alvo.embalagem && precoCx > 0 ? numeroEntre(arred(precoCx / fatorCx, 4), 2, 4) : undefined;
    const { somou, desfazer } = carrinho.adicionar(item, { ...(variacao ? { variacao } : {}), ...(alvo.embalagem ? { quantidade: fatorCx } : {}), ...(valorUnit ? { valor_unit: valorUnit } : {}) });
    feedback("ok", som);
    setAviso("");
    setNaoAchado("");
    const nome = `${item.nome}${variacao ? ` ${variacao.variacao}` : ""}${alvo.embalagem ? ` · ${alvo.embalagem.sigla} ×${Number(alvo.embalagem.fator)}` : ""}`;
    if (continuo) {
      setPergunta(null);
      pausado.current = false;
      setLidos((l) => [{ chave: ++sequencia.current, nome, somou, desfazer }, ...l].slice(0, 20));
    } else {
      toast(`${somou ? "Somou 1" : "Adicionado"}: ${nome}`, "ok", { rotulo: "Desfazer", aoTocar: desfazer });
      onFechar();
    }
  }

  async function aoLer(bruto: string, origem: "camera" | "manual") {
    const agora = Date.now();
    if (origem === "camera") {
      if (ocupado.current || pausado.current) return;
      // a câmera enxerga o mesmo código muitas vezes por segundo: o mesmo valor só vale de novo depois de 2 s
      if (bruto === ultimo.current.c && agora - ultimo.current.t < 2000) {
        ultimo.current.t = agora;
        return;
      }
    }
    ocupado.current = true;
    ultimo.current = { c: bruto, t: agora };
    try {
      if (separacao) {
        const r = await separacao.aoLer(bruto);
        feedback(r.ok ? "ok" : "erro", som);
        setAviso(r.texto);
        return;
      }
      // sem catálogo no aparelho (primeira vez, ainda sem sinal baixado): pergunta ao servidor pelo texto
      let base = itens.current;
      if (!base.length) {
        try {
          base = (await consultarCatalogo(escopo, { q: extrairCodigo(bruto), per_page: 50 })).items;
        } catch {
          // a consulta falhou (rede ou servidor): não é «produto não encontrado», então sem som de erro e sem marcar o código como desconhecido
          setAviso("Não consegui consultar o catálogo agora. Confira o sinal e leia de novo.");
          return;
        }
      }
      const r = casarCodigo(bruto, base);
      if (r.resultado === "invalido") {
        setAviso(`Leitura incerta (${r.codigo}). Aproxime e tente de novo.`);
        if (origem === "manual") feedback("erro", som);
      } else if (r.resultado === "nenhum") {
        feedback("erro", som);
        toast(`Código ${r.codigo} não encontrado no catálogo`, "erro");
        if (continuo) setNaoAchado(r.codigo);
        else {
          onNaoAchou(r.codigo);
          onFechar();
        }
      } else if (r.resultado === "ambiguo") {
        feedback("ok", som);
        pausado.current = true;
        setPergunta({ codigo: r.codigo, opcoes: r.candidatos });
      } else await escolher(r.candidatos[0]);
    } finally {
      ocupado.current = false;
    }
  }
  // câmera + leitura contínua dos quadros (o hook); sem trava de repetição aqui: `aoLer` cuida dela com `ultimo` e `ocupado`
  const cam = useCamera(true, (valor) => void aoLer(valor, "camera"), pausado, { repetirApos: 0 });
  const fase = cam.fase;

  return (
    <div className="cp-lc" data-testid="leitor" data-fase={fase}>
      {pergunta && (
        <div className="cp-lc-qual" data-testid="leitor-pergunta">
          <h3>Qual destes?</h3>
          <p className="cp-lc-sub">O código <span className="mono">{pergunta.codigo}</span> está em {pergunta.opcoes.length} produtos</p>
          <ul>
            {pergunta.opcoes.map((o) => {
              const i = o.item;
              const saldo = saldoVendavel(o.variacao ?? i, hojeISO());
              const emLoja = Number(o.variacao?.estoque ?? i.estoque) || 0;
              return (
                <li key={o.variacao?.item_id ?? i.id}>
                  <button type="button" className="cp-lc-opt" onClick={() => void escolher(o)} data-testid="leitor-opcao">
                    <FotoProduto id={i.foto_id} nome="" />
                    <span className="cp-lc-opt-tx">
                      <b>{i.nome}{o.variacao ? ` ${o.variacao.variacao}` : ""}</b>
                      <small><span className="mono">{o.variacao?.codigo ?? i.codigo}</span>{i.tipo !== "servico" && ` · ${saldo > 0 ? `${qtdTexto(saldo)} ${i.unidade}`.trim() : emLoja > 0 ? "vencido" : "sem estoque"}`} · <PrecoProduto item={{ id: i.id, variacao_id: o.variacao?.item_id, grupo_id: i.grupo_id, unidade: i.unidade }} preco={precoPadrao({ ...i, precos: o.variacao?.precos.length ? o.variacao.precos : i.precos })} promos={promos} className="num" /></small>
                    </span>
                    <CaretRight className="ic" />
                  </button>
                </li>
              );
            })}
          </ul>
          <button type="button" className="btn" onClick={() => (setPergunta(null), (pausado.current = false))}>Voltar à câmera</button>
        </div>
      )}
      {/* a câmera continua montada (só some da tela) enquanto o vendedor escolhe: senão o vídeo perderia a imagem */}
      <div hidden={!!pergunta}>
        <>
          <CameraLeitor cam={cam} dica="Aponte para o código de barras ou QR" testidVideo="leitor-video" testidSemCamera="leitor-sem-camera" testidLanterna="leitor-lanterna" aviso={fase === "iniciando" || fase === "lendo" ? "" : AVISO_SEM_CAMERA[fase]} />

          <p className="cp-lc-status" role="status" aria-live="polite">
            {aviso}
            {naoAchado && (
              <>
                {" "}Código {naoAchado} não encontrado.{" "}
                <button type="button" className="cp-lc-link" onClick={() => (onNaoAchou(naoAchado), onFechar())} data-testid="leitor-buscar">Buscar no catálogo</button>
              </>
            )}
          </p>

          <div className="cp-chips" role="group" aria-label="Opções do leitor">
            <button type="button" className={`cp-chip ${continuo ? "on" : ""}`} aria-pressed={continuo} data-testid="leitor-continuo" onClick={() => (gravarPref(PREF_CONTINUO, !continuo), setContinuo(!continuo))}>
              <Stack className="ic" />Ler vários
            </button>
            <button type="button" className={`cp-chip ${som ? "on" : ""}`} aria-pressed={som} data-testid="leitor-som" onClick={() => (gravarPref(PREF_SOM, !som), setSom(!som))}>
              {som ? <SpeakerHigh className="ic" /> : <SpeakerSlash className="ic" />}Som
            </button>
          </div>

          <form
            className="cp-lc-manual"
            onSubmit={(e) => {
              e.preventDefault();
              const v = manual.trim();
              if (!v) return;
              setManual("");
              void aoLer(v, "manual");
            }}
          >
            <label className="cp-busca">
              <Barcode className="ic" />
              <input value={manual} onChange={(e) => setManual(e.target.value)} enterKeyHint="search" autoComplete="off" autoCapitalize="characters" spellCheck={false} placeholder="Digitar o código" aria-label="Digitar o código" data-testid="leitor-manual" />
            </label>
            <button type="submit" className="btn primary cp-lc-ok" disabled={!manual.trim()}>Buscar</button>
          </form>
          <p className="cp-lc-nota">O leitor Bluetooth funciona como teclado: leia dentro do campo acima.</p>

          {lidos.length > 0 && (
            <section className="cp-lc-lidos" aria-label="Lidos agora">
              <h3>No pedido agora · {lidos.length}</h3>
              <ul>
                {lidos.map((l, n) => (
                  <li key={l.chave} data-testid="leitor-lido">
                    <span>{l.somou ? "Somou 1" : "Adicionado"}: {l.nome}</span>
                    {n === 0 && (
                      <button type="button" className="cp-lc-link" onClick={() => (l.desfazer(), setLidos((x) => x.slice(1)))} data-testid="leitor-desfazer">
                        <ArrowUUpLeft className="ic" />Desfazer
                      </button>
                    )}
                  </li>
                ))}
              </ul>
              <button type="button" className="btn" onClick={onFechar}>Concluir</button>
            </section>
          )}
        </>
      </div>
      {folha && (
        <FolhaProduto
          item={folha}
          onClose={() => {
            setFolha(null);
            pausado.current = false;
          }}
        />
      )}
    </div>
  );
}
