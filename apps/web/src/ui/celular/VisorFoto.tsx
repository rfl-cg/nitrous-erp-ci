// CEL-09A: visor de foto em tela cheia, único para todo o ERP no celular (desenhos foto-2.webp e foto-3.webp).
// - Nunca abre sem foto.
// - Usa a imagem original (`/anexos/{id}`) via `useImagemProtegida`, com reserva `/campo/foto/{id}` quando sem acesso ao anexo ou sem conexão.
// - Pinça, toque duplo no ponto, botão de lupa (alternativa acessível), arraste 1:1 interrompível, deslizar entre fotos, deslizar para baixo ou «Fechar».
// - `useLayer` preserva rolagem, devolve o foco ao botão que abriu e fecha com Esc / «voltar» do aparelho.
import { CaretLeft, CaretRight, MagnifyingGlassMinus, MagnifyingGlassPlus, X } from "@phosphor-icons/react";
import { useCallback, useEffect, useRef, useState, type KeyboardEvent, type PointerEvent } from "react";
import { createPortal } from "react-dom";
import { useEstadoDaTela } from "../../lib/estado-da-tela";
import { useImagemProtegida } from "../../lib/imagem";
import { reduzMovimento } from "../../lib/midia";
import { useModoUI } from "../../shell/modo-ui";
import { useCan } from "../../lib/session";
import { emCss } from "../../lib/tamanho-tela";
import { FotoProduto } from "../FotoProduto";
import { useLayer } from "../layers";
import { Spinner } from "../ui";
import "./celular.css";
import "./visor-foto.css";

export type FotoDoVisor = {
  id: string;
  titulo: string;
  subtitulo?: string;
};

export type VisorAberto = { fotos: readonly FotoDoVisor[]; indice: number } | null;

/** O visor aberto por uma tela mora no estado dela (`lib/estado-da-tela`): girar o aparelho troca a vista e a foto continua aberta. */
export const useVisorDaTela = (chave = "visor") => useEstadoDaTela<VisorAberto>(chave, null);

/** Desenha o visor guardado em `chave`; quem troca de vista o põe acima das duas. */
export function VisorDaTela({ chave }: { chave?: string }) {
  const [visor, setVisor] = useVisorDaTela(chave);
  return visor ? <VisorFoto fotos={visor.fotos} indiceInicial={visor.indice} onFechar={() => setVisor(null)} /> : null;
}

/** Visor aberto de dentro do resumo do produto: no celular quem o desenha é a folha, por cima dela mesma. */
export const VISOR_DO_RESUMO = "resumo:visor";

/** Os visores de uma tela de produtos, acima das duas vistas; fora do celular a folha do resumo não existe e o visor dela vem para cá. */
export function VisoresDaTela() {
  const modo = useModoUI();
  return (
    <>
      <VisorDaTela />
      {modo !== "celular" && <VisorDaTela chave={VISOR_DO_RESUMO} />}
    </>
  );
}

/**
 * Galeria de um produto com variações: uma entrada por foto, sem repetir. A foto de uma só variação leva o nome dela; a foto
 * que várias usam (a variação sem foto própria recebe a do produto) leva o nome do produto.
 */
export function galeriaDeVariacoes(variacoes: readonly { variacao: string; foto_id?: string | null }[], produto: string, fotoDoProduto?: string | null): FotoDoVisor[] {
  const donos = new Map<string, string[]>();
  for (const v of variacoes) {
    const id = v.foto_id ?? fotoDoProduto;
    if (id) donos.set(id, [...(donos.get(id) ?? []), v.variacao]);
  }
  return [...donos].map(([id, nomes]) => (nomes.length === 1 && id !== fotoDoProduto ? { id, titulo: nomes[0], subtitulo: produto } : { id, titulo: produto }));
}

export type VisorFotoProps = {
  fotos: readonly FotoDoVisor[];
  indiceInicial?: number;
  onFechar: () => void;
};

const ZOOM_MIN = 1;
const ZOOM_MAX = 4;
const ZOOM_TOQUE = 2.5;

const limitar = (v: number, min: number, max: number) => Math.max(min, Math.min(max, v));
const elastic = (v: number, min: number, max: number) => {
  if (v < min) return min + (v - min) * 0.25;
  if (v > max) return max + (v - max) * 0.25;
  return v;
};

/** Baixa a imagem original (`/anexos/{id}`) quando permitido; sem acesso ao anexo ou sem conexão, cai para a maior miniatura disponível (`/campo/foto/{id}`). */
function useFotoOriginal(id: string | null, ativo = true) {
  const can = useCan();
  const podeAnexo = can("itens.produtos.ver");
  const original = useImagemProtegida(id && podeAnexo ? `/anexos/${id}` : null, { ativo });
  const usarGrande = Boolean(id && (!podeAnexo || original.erro));
  const grande = useImagemProtegida(usarGrande ? `/campo/foto/${id}?w=1024` : null, { ativo });
  const usarMedia = Boolean(id && usarGrande && grande.erro);
  const media = useImagemProtegida(usarMedia ? `/campo/foto/${id}?w=640` : null, { ativo });
  const usarPequena = Boolean(id && usarMedia && media.erro);
  const pequena = useImagemProtegida(usarPequena ? `/campo/foto/${id}?w=320` : null, { ativo });
  const url = original.url ?? grande.url ?? media.url ?? pequena.url;
  const erro = Boolean(ativo && id && !url && (!podeAnexo || original.erro) && grande.erro && media.erro && pequena.erro);
  return { url, erro };
}

type EstadoGesto = {
  escala: number;
  x: number;
  y: number;
  /** 'nenhum' | 'pan' | 'fechar' | 'trocar' | 'pinca' */
  modo: "nenhum" | "pan" | "fechar" | "trocar" | "pinca";
  pointers: Map<number, { x: number; y: number }>;
  inicioX: number;
  inicioY: number;
  baseX: number;
  baseY: number;
  baseEscala: number;
  distInicial: number;
  ultimoTempo: number;
  velX: number;
  velY: number;
  ultimoToque: { t: number; x: number; y: number } | null;
};

export function VisorFoto({ fotos, indiceInicial = 0, onFechar }: VisorFotoProps) {
  const aberta = fotos.length > 0;
  const [indice, setIndice] = useState(() => limitar(indiceInicial, 0, Math.max(0, fotos.length - 1)));
  const [ampliada, setAmpliada] = useState(false);
  const [recarregando, setRecarregando] = useState(false);
  const raizRef = useRef<HTMLDivElement>(null);
  const palcoRef = useRef<HTMLDivElement>(null);
  const quadroRef = useRef<HTMLDivElement>(null);

  const g = useRef<EstadoGesto>({
    escala: 1,
    x: 0,
    y: 0,
    modo: "nenhum",
    pointers: new Map(),
    inicioX: 0,
    inicioY: 0,
    baseX: 0,
    baseY: 0,
    baseEscala: 1,
    distInicial: 0,
    ultimoTempo: 0,
    velX: 0,
    velY: 0,
    ultimoToque: null,
  });

  useEffect(() => {
    setIndice(limitar(indiceInicial, 0, Math.max(0, fotos.length - 1)));
  }, [indiceInicial, fotos.length]);

  useEffect(() => {
    if (!recarregando) return;
    setRecarregando(false);
  }, [recarregando]);

  useLayer(aberta, raizRef, onFechar, true, true);

  const aplicarTransform = useCallback((escala: number, x: number, y: number, animar: boolean) => {
    const el = quadroRef.current;
    const fundo = raizRef.current;
    g.current.escala = escala;
    g.current.x = x;
    g.current.y = y;
    if (el) {
      el.style.transition = animar && !reduzMovimento() ? "transform 220ms var(--ease)" : "";
      el.style.transform = `translate3d(${x}px, ${y}px, 0) scale(${escala})`;
    }
    if (fundo) {
      fundo.style.transition = animar && !reduzMovimento() ? "opacity 180ms var(--ease)" : "";
      fundo.style.opacity = "1";
    }
    setAmpliada(escala > 1.05);
  }, []);

  // ao trocar de foto, volta à escala 1
  const irPara = useCallback(
    (novo: number) => {
      const clamped = limitar(novo, 0, fotos.length - 1);
      setIndice(clamped);
      aplicarTransform(1, 0, 0, false);
    },
    [fotos.length, aplicarTransform],
  );

  const limitesPan = useCallback((escala: number) => {
    const palco = palcoRef.current;
    if (!palco || escala <= 1) return { maxX: 0, maxY: 0 };
    const r = palco.getBoundingClientRect();
    return { maxX: (emCss(r.width) * (escala - 1)) / 2, maxY: (emCss(r.height) * (escala - 1)) / 2 };
  }, []);

  const alternarLupa = useCallback(() => {
    if (g.current.escala > 1.05) aplicarTransform(1, 0, 0, true);
    else aplicarTransform(ZOOM_TOQUE, 0, 0, true);
  }, [aplicarTransform]);

  const atual = fotos[limitar(indice, 0, Math.max(0, fotos.length - 1))];
  const { url, erro } = useFotoOriginal(atual?.id ?? null, !recarregando);

  if (!aberta || !atual) return null;

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key === "ArrowRight" && indice < fotos.length - 1) {
      e.preventDefault();
      irPara(indice + 1);
    } else if (e.key === "ArrowLeft" && indice > 0) {
      e.preventDefault();
      irPara(indice - 1);
    } else if (e.key === "+" || e.key === "=") {
      e.preventDefault();
      aplicarTransform(ZOOM_TOQUE, 0, 0, true);
    } else if (e.key === "-") {
      e.preventDefault();
      aplicarTransform(1, 0, 0, true);
    }
  };

  const capturarEstadoAtual = () => {
    const el = quadroRef.current;
    if (!el) return;
    const mat = getComputedStyle(el).transform;
    if (mat && mat !== "none") {
      const m = new DOMMatrixReadOnly(mat);
      g.current.escala = Math.max(ZOOM_MIN, m.a || 1);
      g.current.x = m.m41;
      g.current.y = m.m42;
    }
    el.style.transition = "";
    if (raizRef.current) raizRef.current.style.transition = "";
  };

  const onPointerDown = (e: PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0 && e.pointerType === "mouse") return;
    const alvo = e.target as Element;
    if (alvo.closest("button")) return;
    capturarEstadoAtual();
    e.currentTarget.setPointerCapture(e.pointerId);
    const st = g.current;
    st.pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });
    st.ultimoTempo = e.timeStamp;
    st.velX = 0;
    st.velY = 0;

    if (st.pointers.size === 2) {
      const [p1, p2] = [...st.pointers.values()];
      st.modo = "pinca";
      st.distInicial = Math.hypot(p2.x - p1.x, p2.y - p1.y) || 1;
      st.baseEscala = st.escala;
      st.baseX = st.x;
      st.baseY = st.y;
      st.inicioX = (p1.x + p2.x) / 2;
      st.inicioY = (p1.y + p2.y) / 2;
      return;
    }

    st.modo = st.escala > 1.05 ? "pan" : "nenhum";
    st.inicioX = e.clientX;
    st.inicioY = e.clientY;
    st.baseX = st.x;
    st.baseY = st.y;
  };

  const onPointerMove = (e: PointerEvent<HTMLDivElement>) => {
    const st = g.current;
    const anterior = st.pointers.get(e.pointerId);
    if (!anterior) return;
    const dt = Math.max(1, e.timeStamp - st.ultimoTempo);
    st.velX = emCss(e.clientX - anterior.x) / dt;
    st.velY = emCss(e.clientY - anterior.y) / dt;
    st.ultimoTempo = e.timeStamp;
    st.pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });

    const el = quadroRef.current;
    const fundo = raizRef.current;
    if (!el) return;

    if (st.pointers.size === 2) {
      const [p1, p2] = [...st.pointers.values()];
      const dist = Math.hypot(p2.x - p1.x, p2.y - p1.y) || 1;
      const novaEscala = limitar(st.baseEscala * (dist / st.distInicial), 0.85, ZOOM_MAX);
      const midX = (p1.x + p2.x) / 2;
      const midY = (p1.y + p2.y) / 2;
      st.escala = novaEscala;
      st.x = st.baseX + emCss(midX - st.inicioX);
      st.y = st.baseY + emCss(midY - st.inicioY);
      el.style.transform = `translate3d(${st.x}px, ${st.y}px, 0) scale(${st.escala})`;
      return;
    }

    const dx = emCss(e.clientX - st.inicioX);
    const dy = emCss(e.clientY - st.inicioY);

    if (st.modo === "nenhum" && (Math.abs(dx) > 8 || Math.abs(dy) > 8)) {
      st.modo = Math.abs(dx) > Math.abs(dy) && fotos.length > 1 ? "trocar" : "fechar";
    }

    if (st.modo === "pan") {
      const { maxX, maxY } = limitesPan(st.escala);
      st.x = elastic(st.baseX + dx, -maxX, maxX);
      st.y = elastic(st.baseY + dy, -maxY, maxY);
      el.style.transform = `translate3d(${st.x}px, ${st.y}px, 0) scale(${st.escala})`;
    } else if (st.modo === "trocar") {
      const naBorda = (indice === 0 && dx > 0) || (indice === fotos.length - 1 && dx < 0);
      st.x = naBorda ? dx * 0.25 : dx;
      st.y = 0;
      el.style.transform = `translate3d(${st.x}px, 0, 0) scale(1)`;
    } else if (st.modo === "fechar") {
      st.x = 0;
      st.y = dy < 0 ? dy * 0.2 : dy;
      el.style.transform = `translate3d(0, ${st.y}px, 0) scale(1)`;
      if (fundo) fundo.style.opacity = String(limitar(1 - Math.max(0, st.y) / 360, 0.35, 1));
    }
  };

  const finalizarPonteiro = (e: PointerEvent<HTMLDivElement>, cancelado: boolean) => {
    const st = g.current;
    if (!st.pointers.has(e.pointerId)) return;
    st.pointers.delete(e.pointerId);

    if (st.pointers.size > 0) {
      // sobrou um dedo depois da pinça: passa a pan
      const [restante] = [...st.pointers.values()];
      st.modo = st.escala > 1.05 ? "pan" : "nenhum";
      st.inicioX = restante.x;
      st.inicioY = restante.y;
      st.baseX = st.x;
      st.baseY = st.y;
      return;
    }

    const dx = emCss(e.clientX - st.inicioX);
    const dy = emCss(e.clientY - st.inicioY);
    const foiToque = !cancelado && st.modo !== "pinca" && Math.abs(dx) < 10 && Math.abs(dy) < 10;

    if (foiToque) {
      const agora = e.timeStamp;
      const ult = st.ultimoToque;
      if (ult && agora - ult.t < 320 && Math.hypot(e.clientX - ult.x, e.clientY - ult.y) < 40) {
        st.ultimoToque = null;
        if (st.escala > 1.05) {
          aplicarTransform(1, 0, 0, true);
        } else {
          const r = palcoRef.current?.getBoundingClientRect();
          const cx = r ? emCss(e.clientX - (r.left + r.width / 2)) : 0;
          const cy = r ? emCss(e.clientY - (r.top + r.height / 2)) : 0;
          const { maxX, maxY } = limitesPan(ZOOM_TOQUE);
          const tx = limitar(-cx * (ZOOM_TOQUE - 1), -maxX, maxX);
          const ty = limitar(-cy * (ZOOM_TOQUE - 1), -maxY, maxY);
          aplicarTransform(ZOOM_TOQUE, tx, ty, true);
        }
      } else {
        st.ultimoToque = { t: agora, x: e.clientX, y: e.clientY };
      }
      st.modo = "nenhum";
      return;
    }

    if (st.modo === "fechar") {
      st.modo = "nenhum";
      if (!cancelado && (st.y > 120 || st.velY > 0.5)) {
        onFechar();
        return;
      }
      aplicarTransform(1, 0, 0, true);
      return;
    }

    if (st.modo === "trocar") {
      st.modo = "nenhum";
      const larg = palcoRef.current ? emCss(palcoRef.current.getBoundingClientRect().width) : 360;
      if (!cancelado && (st.x < -larg * 0.25 || st.velX < -0.45) && indice < fotos.length - 1) {
        irPara(indice + 1);
        return;
      }
      if (!cancelado && (st.x > larg * 0.25 || st.velX > 0.45) && indice > 0) {
        irPara(indice - 1);
        return;
      }
      aplicarTransform(1, 0, 0, true);
      return;
    }

    // pan ou pinça: prende dentro dos limites (ou volta a 1× se ficou menor que 1,08)
    st.modo = "nenhum";
    const escalaFinal = st.escala < 1.08 ? 1 : limitar(st.escala, ZOOM_MIN, ZOOM_MAX);
    const { maxX, maxY } = limitesPan(escalaFinal);
    aplicarTransform(escalaFinal, limitar(st.x, -maxX, maxX), limitar(st.y, -maxY, maxY), true);
  };

  return createPortal(
    <div
      ref={raizRef}
      className="cel cel-vf-fundo"
      role="dialog"
      aria-modal="true"
      aria-label={`Foto de ${atual.titulo}`}
      tabIndex={-1}
      data-testid="visor-foto"
      onKeyDown={onKeyDown}
    >
      <header className="cel-vf-topo">
        <button type="button" className="cel-topo-bt" aria-label="Fechar" onClick={onFechar} data-testid="visor-foto-fechar">
          <X aria-hidden="true" />
        </button>
        <div className="cel-vf-titulo">
          <h2>{atual.titulo}</h2>
          {atual.subtitulo && <p>{atual.subtitulo}</p>}
        </div>
        <button
          type="button"
          className="cel-topo-bt"
          aria-label={ampliada ? "Reduzir foto" : "Ampliar foto"}
          aria-pressed={ampliada}
          onClick={alternarLupa}
          data-testid="visor-foto-lupa"
        >
          {ampliada ? <MagnifyingGlassMinus aria-hidden="true" /> : <MagnifyingGlassPlus aria-hidden="true" />}
        </button>
      </header>

      <div
        ref={palcoRef}
        className="cel-vf-palco"
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={(e) => finalizarPonteiro(e, false)}
        onPointerCancel={(e) => finalizarPonteiro(e, true)}
      >
        <div ref={quadroRef} className="cel-vf-quadro">
          {url ? (
            <img src={url} alt={atual.titulo} className="cel-vf-img" draggable={false} data-testid="visor-foto-img" />
          ) : erro ? (
            <div className="cel-vf-erro" role="alert">
              <p>Não foi possível carregar a foto.</p>
              <button type="button" className="btn cel-bt" onClick={() => setRecarregando(true)}>
                Tentar novamente
              </button>
            </div>
          ) : (
            <Spinner />
          )}
        </div>

        {!ampliada && fotos.length > 1 && indice > 0 && (
          <button type="button" className="cel-vf-seta ant" aria-label="Foto anterior" onClick={() => irPara(indice - 1)}>
            <CaretLeft aria-hidden="true" />
          </button>
        )}
        {!ampliada && fotos.length > 1 && indice < fotos.length - 1 && (
          <button type="button" className="cel-vf-seta prox" aria-label="Próxima foto" onClick={() => irPara(indice + 1)}>
            <CaretRight aria-hidden="true" />
          </button>
        )}

        {!ampliada && fotos.length > 1 && (
          <p className="cel-vf-conta" role="status" aria-live="polite" data-testid="visor-foto-conta">
            Foto {indice + 1} de {fotos.length}
          </p>
        )}
      </div>

      {fotos.length > 1 && (
        <div className="cel-vf-minis" role="group" aria-label="Fotos do produto">
          {fotos.map((f, i) => (
            <button
              type="button"
              key={`${f.id}:${i}`}
              className="cel-vf-mini"
              aria-pressed={i === indice}
              onClick={() => irPara(i)}
            >
              <span className="cel-vf-mini-box">
                <FotoProduto id={f.id} nome="" w={96} />
              </span>
              <span>{f.titulo}</span>
            </button>
          ))}
        </div>
      )}
    </div>,
    document.body,
  );
}

/** Foto do produto numa `LinhaProduto` que amplia ao toque: `toque` vai em `toqueFoto` e `visor` uma vez na tela. */
export function useFotoAmpliavel(chave: string) {
  const [visor, setVisor] = useVisorDaTela(chave);
  // o visor sai deste mesmo estado: fora de um `EstadoDaTela`, um `VisorDaTela` à parte teria o próprio estado e nunca abriria
  return {
    /** Com a foto ampliada na frente, a tela para o que roda por trás dela (a câmera de leitura). */
    aberto: !!visor,
    toque: (foto: string | null | undefined, nome: string) => (foto ? { rotulo: `Ampliar a foto de ${nome}`, aoTocar: () => setVisor({ fotos: [{ id: foto, titulo: nome }], indice: 0 }) } : undefined),
    visor: visor ? <VisorFoto fotos={visor.fotos} indiceInicial={visor.indice} onFechar={() => setVisor(null)} /> : null,
  };
}
