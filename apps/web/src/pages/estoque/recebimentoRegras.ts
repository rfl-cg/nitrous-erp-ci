// Regras compartilhadas do recebimento de compra (CEL-11): usadas pelo modal de computador/tablet
// (`RecebimentoCompra.tsx`) e pela tela com câmera do celular (`celular/RecebimentoCelular.tsx`), sem duplicação.
import { ApiError, type Schemas } from "@nitrous/api-client";
import { useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useState } from "react";
import { apagar, gravarJson, lerJson } from "../../lib/armazenamento";
import { casarCodigo, type EmbalagemLeitura, type ItemLeitura } from "../../lib/codigo-produto";
import { msgErro } from "../../lib/erro";
import { apiNum, arred, parseNum, virgula } from "../../lib/numeros";
import { novoId } from "../../lib/id";
import { reduzirFoto } from "../../lib/reduzir-foto";
import { api, useMe } from "../../lib/session";
import { useCodigoGerente } from "../../ui/CodigoGerenteModal";
import { useToast } from "../../ui/ui";
import type { LoteCampos } from "./loteComum";

export type LinhaRecebimento = Schemas["LinhaARecebel"];
export type RecebimentoFeito = Schemas["Recebimento"];
export type ConferenciaResultado = Schemas["ConferenciaRecebimento"];

export type ErrosLinhaRecebimento = {
  quantidade?: string;
  lote?: string;
  validade?: string;
  fabricacao?: string;
  avaria?: string;
};

export type ErrosGeraisRecebimento = {
  nfe_numero?: string;
  observacao?: string;
};

export type ErroEnvioRecebimento = {
  ordem?: number;
  campo?: keyof ErrosLinhaRecebimento | keyof ErrosGeraisRecebimento;
  mensagem: string;
};

export type CandidatoLeitura = {
  linha: LinhaRecebimento;
  embalagem?: EmbalagemLeitura;
  delta: number;
};

export type ResultadoLeitura =
  | { ok: true; tipo: "somado"; linha: LinhaRecebimento; delta: number; novaQtd: number; embalagem?: EmbalagemLeitura }
  | { ok: false; tipo: "vazio" }
  | { ok: false; tipo: "ambiguo"; codigo: string; candidatos: CandidatoLeitura[] }
  | { ok: false; tipo: "invalido"; codigo: string }
  | { ok: false; tipo: "ja_recebido"; codigo: string; linha: LinhaRecebimento }
  | { ok: false; tipo: "nao_encontrado"; codigo: string };

export type FotoAvaria = {
  id: string;
  arquivo: File;
  url: string;
  nome: string;
};

type RascunhoRecebimento = {
  qtds: Record<number, string>;
  lotes: Record<number, LoteCampos>;
  avarias: Record<number, string>;
  nfe: string;
  obs: string;
  ultimoLido?: number | null;
};

const CHAVE_RASCUNHO_PREFIXO = "nitrous:recebimento:";

function chaveRascunho(escopo: string, compraId: string): string {
  return `${CHAVE_RASCUNHO_PREFIXO}${escopo}:${compraId}`;
}

function ehRascunhoValido(v: unknown): v is RascunhoRecebimento {
  if (!v || typeof v !== "object") return false;
  const o = v as Record<string, unknown>;
  return (
    typeof o.qtds === "object" &&
    o.qtds !== null &&
    typeof o.lotes === "object" &&
    o.lotes !== null &&
    typeof o.avarias === "object" &&
    o.avarias !== null &&
    typeof o.nfe === "string" &&
    typeof o.obs === "string"
  );
}

/** Converte o fator da embalagem lida para a unidade da linha da compra. */
export function deltaDaEmbalagem(embalagem: EmbalagemLeitura | undefined, fatorLinha: string): number {
  if (!embalagem) return 1;
  const fEmb = parseNum(embalagem.fator) || 1;
  const fLinha = parseNum(fatorLinha) || 1;
  const d = arred(fEmb / fLinha, 3);
  return d > 0 ? d : 1;
}

/**
 * Casa o código lido (câmera, teclado ou leitor Bluetooth) com as linhas da compra e suas embalagens.
 * Prioriza linhas ainda recebíveis; se só existir em linha já concluída, avisa sem somar.
 */
export function casarLinhaCompra(
  bruto: string,
  linhas: readonly LinhaRecebimento[],
  embalagensPorItem: ReadonlyMap<string, readonly EmbalagemLeitura[]>,
):
  | { tipo: "vazio" }
  | { tipo: "unico"; candidato: CandidatoLeitura }
  | { tipo: "ambiguo"; codigo: string; candidatos: CandidatoLeitura[] }
  | { tipo: "invalido"; codigo: string }
  | { tipo: "ja_recebido"; codigo: string; linha: LinhaRecebimento }
  | { tipo: "nao_encontrado"; codigo: string } {
  const texto = bruto.trim();
  if (!texto) return { tipo: "vazio" };

  const paraLeitura = (lista: readonly LinhaRecebimento[]): ItemLeitura[] =>
    lista.map((l) => ({
      id: String(l.ordem),
      codigo: l.codigo,
      codigo_barras: l.codigo_barras,
      embalagens: [...(embalagensPorItem.get(l.item_id) ?? [])],
    }));

  const porOrdem = new Map(linhas.map((l) => [l.ordem, l]));
  const recebiveis = linhas.filter((l) => l.recebivel);
  const r = casarCodigo(texto, paraLeitura(recebiveis));

  if (r.resultado === "unico") {
    const alvo = r.candidatos[0];
    const linha = porOrdem.get(Number(alvo.item.id));
    if (linha) {
      return { tipo: "unico", candidato: { linha, embalagem: alvo.embalagem, delta: deltaDaEmbalagem(alvo.embalagem, linha.fator) } };
    }
  }
  if (r.resultado === "ambiguo") {
    const candidatos: CandidatoLeitura[] = [];
    for (const alvo of r.candidatos) {
      const linha = porOrdem.get(Number(alvo.item.id));
      if (linha) candidatos.push({ linha, embalagem: alvo.embalagem, delta: deltaDaEmbalagem(alvo.embalagem, linha.fator) });
    }
    if (candidatos.length === 1) return { tipo: "unico", candidato: candidatos[0] };
    if (candidatos.length > 1) return { tipo: "ambiguo", codigo: r.codigo, candidatos };
  }
  if (r.resultado === "invalido") {
    return { tipo: "invalido", codigo: r.codigo };
  }

  // Não casou com nenhuma linha recebível: confere se é de alguma linha já totalmente recebida.
  const concluidas = linhas.filter((l) => !l.recebivel);
  if (concluidas.length > 0) {
    const rc = casarCodigo(texto, paraLeitura(concluidas));
    if (rc.candidatos.length > 0) {
      const linha = porOrdem.get(Number(rc.candidatos[0].item.id));
      if (linha) return { tipo: "ja_recebido", codigo: rc.codigo, linha };
    }
  }
  return { tipo: "nao_encontrado", codigo: r.codigo };
}

export function useInvalidarCompra() {
  const qc = useQueryClient();
  return (compraId?: string) => {
    for (const k of ["compra", "compra-recebimento", "compra-recebimentos", "compra-devolvivel", "compras-produtos"]) {
      qc.invalidateQueries({ queryKey: [k] }); // chave-dinamica: [rota, …] em estoque/Compras.tsx (rota = RotaCompra)
    }
    if (compraId) qc.invalidateQueries({ queryKey: ["anexos", "compra", compraId] });
  };
}

async function prepararFotoAvaria(arquivo: File, codigoRecebimento: number, indice: number): Promise<File> {
  const baseNome = `avaria-recebimento-${codigoRecebimento}-${indice + 1}`;
  if (!arquivo.type.startsWith("image/") || arquivo.size <= 400_000) {
    const ponto = arquivo.name.lastIndexOf(".");
    const ext = ponto >= 0 ? arquivo.name.slice(ponto) : ".jpg";
    return new File([arquivo], `${baseNome}${ext}`, { type: arquivo.type || "image/jpeg" });
  }
  try {
    const dataUrl = await reduzirFoto(arquivo, 1280, 0.72);
    const resp = await fetch(dataUrl);
    const blob = await resp.blob();
    return new File([blob], `${baseNome}.jpg`, { type: "image/jpeg" });
  } catch {
    return new File([arquivo], `${baseNome}.jpg`, { type: arquivo.type || "image/jpeg" });
  }
}

export function useRecebimentoCompra(
  compraId: string,
  open: boolean,
  onClose: () => void,
  opcoes?: { salvarRascunho?: boolean },
) {
  const salvarRascunho = Boolean(opcoes?.salvarRascunho);
  const toast = useToast();
  const invalidar = useInvalidarCompra();
  const me = useMe();
  const escopo = me.data ? `${me.data.user_id}:${me.data.loja_atual.id}` : "";
  const chave = salvarRascunho && escopo && compraId ? chaveRascunho(escopo, compraId) : "";

  // erro-silencioso: erro tratado via estadoDaLista + ErroCarregar/SemConexao em ReceberCompraModalMesa e RecebimentoCelular
  const info = useQuery({
    queryKey: ["compra-recebimento", compraId],
    enabled: open && Boolean(compraId),
    queryFn: () => api.call(api.client.GET("/compras-produtos/{id}/recebimento", { params: { path: { id: compraId } } })),
  });

  const linhas = useMemo(() => info.data?.itens ?? [], [info.data?.itens]);
  const itemIds = useMemo(() => {
    const vistos = new Set<string>();
    const out: string[] = [];
    for (const l of linhas) {
      if (l.item_id && !vistos.has(l.item_id)) {
        vistos.add(l.item_id);
        out.push(l.item_id);
      }
    }
    return out;
  }, [linhas]);

  // Embalagens de cada produto da compra para o leitor reconhecer código de caixa/fardo (OE-10).
  const embalagensQueries = useQueries({
    queries: itemIds.map((itemId) => ({
      queryKey: ["embalagens", itemId],
      enabled: open && Boolean(info.data?.pode_receber),
      staleTime: 60_000,
      queryFn: () => api.call(api.client.GET("/produtos/{id}/embalagens", { params: { path: { id: itemId } } })),
    })),
  });

  const embalagensPorItem = useMemo(() => {
    const mapa = new Map<string, EmbalagemLeitura[]>();
    itemIds.forEach((itemId, idx) => {
      const embs = embalagensQueries[idx]?.data?.embalagens ?? [];
      if (embs.length > 0) {
        mapa.set(
          itemId,
          embs.map((e) => ({ id: e.id, nome: e.nome, sigla: e.sigla, fator: e.fator, codigo_barras: e.codigo_barras, preco: e.preco_venda })),
        );
      }
    });
    return mapa;
  }, [itemIds, embalagensQueries]);

  const embalagensComErro = useMemo(() => embalagensQueries.filter((q) => q.isError), [embalagensQueries]);

  const [qtds, setQtds] = useState<Record<number, string>>({});
  // OE-26: lote que chegou em cada linha (começa pelo digitado na linha da compra)
  const [lotes, setLotes] = useState<Record<number, LoteCampos>>({});
  const [avarias, setAvarias] = useState<Record<number, string>>({});
  const [conferido, setConferido] = useState<ConferenciaResultado | null>(null);
  const [codigo, setCodigo] = useState("");
  const [nfe, setNfe] = useState("");
  const [obs, setObs] = useState("");
  const [ultimoLido, setUltimoLido] = useState<number | null>(null);
  const [fotos, setFotos] = useState<FotoAvaria[]>([]);
  const [fotosEnviadas, setFotosEnviadas] = useState(0);
  const [erroFotos, setErroFotos] = useState("");
  const [erro, setErro] = useState("");
  const [errosPorOrdem, setErrosPorOrdem] = useState<Record<number, ErrosLinhaRecebimento>>({});
  const [errosGerais, setErrosGerais] = useState<ErrosGeraisRecebimento>({});
  const [enviando, setEnviando] = useState(false);
  const { comGerente, node: gerenteNode } = useCodigoGerente();
  const [feito, setFeito] = useState<RecebimentoFeito | null>(null);

  const compraIdRef = useRef(compraId);
  compraIdRef.current = compraId;
  const seqRef = useRef(0);
  const rascunhoCarregadoRef = useRef("");
  const fotosRef = useRef<FotoAvaria[]>(fotos);
  fotosRef.current = fotos;

  const limparUrlsFotos = (lista: readonly FotoAvaria[]) => {
    for (const f of lista) URL.revokeObjectURL(f.url);
  };

  // Libera object URLs ao desmontar
  useEffect(() => {
    return () => {
      limparUrlsFotos(fotosRef.current);
    };
  }, []);

  // Ao trocar de compra ou de usuário/loja: zera o estado transitório e restaura o rascunho apenas desta compra/escopo.
  useEffect(() => {
    seqRef.current += 1;
    setConferido(null);
    setCodigo("");
    setErro("");
    setErrosPorOrdem({});
    setErrosGerais({});
    setFeito(null);
    setFotosEnviadas(0);
    setErroFotos("");
    setFotos((atual) => {
      limparUrlsFotos(atual);
      return [];
    });

    if (chave) {
      const salvo = lerJson<RascunhoRecebimento | null>("sessao", chave, null, ehRascunhoValido);
      if (salvo) {
        setQtds(salvo.qtds);
        setLotes(salvo.lotes);
        setAvarias(salvo.avarias);
        setNfe(salvo.nfe);
        setObs(salvo.obs);
        setUltimoLido(typeof salvo.ultimoLido === "number" ? salvo.ultimoLido : null);
      } else {
        setQtds({});
        setLotes({});
        setAvarias({});
        setNfe("");
        setObs("");
        setUltimoLido(null);
      }
      rascunhoCarregadoRef.current = chave;
    } else {
      setQtds({});
      setLotes({});
      setAvarias({});
      setNfe("");
      setObs("");
      setUltimoLido(null);
      rascunhoCarregadoRef.current = "";
    }
  }, [compraId, chave]);

  const sujo = useMemo(() => {
    if (feito !== null) return false;
    const temQtd = Object.values(qtds).some((v) => v.trim() !== "");
    const temAvaria = Object.values(avarias).some((v) => v.trim() !== "");
    const temLote = Object.keys(lotes).length > 0;
    return temQtd || temAvaria || temLote || nfe.trim() !== "" || obs.trim() !== "" || fotos.length > 0;
  }, [feito, qtds, avarias, lotes, nfe, obs, fotos.length]);

  // Persiste o rascunho na aba (sessionStorage) enquanto aberto no celular; apaga quando vazio ou concluído.
  useEffect(() => {
    if (!salvarRascunho || !chave || !open || rascunhoCarregadoRef.current !== chave) return;
    if (feito !== null || !sujo) {
      apagar("sessao", chave);
      return;
    }
    gravarJson("sessao", chave, { qtds, lotes, avarias, nfe, obs, ultimoLido } satisfies RascunhoRecebimento);
  }, [salvarRascunho, chave, open, feito, sujo, qtds, lotes, avarias, nfe, obs, ultimoLido]);

  const loteDe = (l: { ordem: number; lote: string; validade: string; fabricacao: string }): LoteCampos =>
    lotes[l.ordem] ?? { lote: l.lote, validade: l.validade, fabricacao: l.fabricacao };

  const fotoDaLinha = useMemo(() => new Map(linhas.map((l) => [l.ordem, l.foto_id])), [linhas]);
  const cega = Boolean(info.data?.conferencia_cega);
  // na conferência cega toda linha que ainda espera mercadoria entra na contagem (vazio = zero) e o que chegou é o que foi contado
  const escolhidos = useMemo(
    () => (cega ? linhas.filter((l) => l.recebivel) : linhas.filter((l) => (parseNum(qtds[l.ordem] ?? "") || 0) > 0)),
    [cega, linhas, qtds],
  );
  const contados = useMemo(
    () => (cega ? escolhidos.filter((l) => (parseNum(qtds[l.ordem] ?? "") || 0) > 0) : escolhidos),
    [cega, escolhidos, qtds],
  );

  const alterarQtd = (ordem: number, valor: string) => {
    setQtds((q) => ({ ...q, [ordem]: valor }));
    setErrosPorOrdem((e) => (e[ordem]?.quantidade ? { ...e, [ordem]: { ...e[ordem], quantidade: undefined } } : e));
    setErro("");
  };

  const alterarLote = (ordem: number, valor: LoteCampos) => {
    setLotes((ls) => ({ ...ls, [ordem]: valor }));
    setErrosPorOrdem((e) =>
      e[ordem]?.lote || e[ordem]?.validade || e[ordem]?.fabricacao
        ? { ...e, [ordem]: { ...e[ordem], lote: undefined, validade: undefined, fabricacao: undefined } }
        : e,
    );
    setErro("");
  };

  const alterarAvaria = (ordem: number, valor: string) => {
    setAvarias((a) => ({ ...a, [ordem]: valor }));
    setErrosPorOrdem((e) => (e[ordem]?.avaria ? { ...e, [ordem]: { ...e[ordem], avaria: undefined } } : e));
  };

  const adicionarFotos = (arquivos: FileList | File[] | null) => {
    if (!arquivos) return;
    const lista = Array.from(arquivos).filter((f) => f.size > 0);
    if (lista.length === 0) return;
    setFotos((atual) => [
      ...atual,
      ...lista.map((arquivo) => ({
        id: novoId(),
        arquivo,
        // blob-url:ok revogada em removerFoto, limparEstado, troca de compra e desmontagem
        url: URL.createObjectURL(arquivo),
        nome: arquivo.name,
      })),
    ]);
  };

  const removerFoto = (id: string) => {
    setFotos((atual) => {
      const alvo = atual.find((f) => f.id === id);
      if (alvo) URL.revokeObjectURL(alvo.url);
      return atual.filter((f) => f.id !== id);
    });
  };

  const aplicarCandidato = (cand: CandidatoLeitura): ResultadoLeitura => {
    let novaQtd = cand.delta;
    setQtds((q) => {
      const atual = parseNum(q[cand.linha.ordem] ?? "") || 0;
      novaQtd = arred(atual + cand.delta, 3);
      return { ...q, [cand.linha.ordem]: virgula(String(novaQtd)) };
    });
    setUltimoLido(cand.linha.ordem);
    setErrosPorOrdem((e) => (e[cand.linha.ordem]?.quantidade ? { ...e, [cand.linha.ordem]: { ...e[cand.linha.ordem], quantidade: undefined } } : e));
    setErro("");
    setCodigo("");
    return { ok: true, tipo: "somado", linha: cand.linha, delta: cand.delta, novaQtd, embalagem: cand.embalagem };
  };

  const lerCodigo = (bruto: string, opcoesLeitura?: { semToast?: boolean }): ResultadoLeitura => {
    const res = casarLinhaCompra(bruto, linhas, embalagensPorItem);
    if (res.tipo === "vazio") return { ok: false, tipo: "vazio" };
    if (res.tipo === "unico") return aplicarCandidato(res.candidato);
    if (res.tipo === "ambiguo") {
      if (!opcoesLeitura?.semToast) toast("Código em mais de um produto: digite a quantidade na linha certa.", "erro");
      return { ok: false, tipo: "ambiguo", codigo: res.codigo, candidatos: res.candidatos };
    }
    if (res.tipo === "ja_recebido") {
      if (!opcoesLeitura?.semToast) toast("Este código não está entre os itens a receber desta compra.", "erro");
      return { ok: false, tipo: "ja_recebido", codigo: res.codigo, linha: res.linha };
    }
    if (res.tipo === "invalido") {
      if (!opcoesLeitura?.semToast) toast("Este código não está entre os itens a receber desta compra.", "erro");
      return { ok: false, tipo: "invalido", codigo: res.codigo };
    }
    if (!opcoesLeitura?.semToast) toast("Este código não está entre os itens a receber desta compra.", "erro");
    return { ok: false, tipo: "nao_encontrado", codigo: res.codigo };
  };

  const itensDaContagem = (lista: readonly LinhaRecebimento[] = escolhidos) =>
    lista.map((l) => {
      const q = parseNum(qtds[l.ordem] ?? "") || 0;
      return {
        ordem: l.ordem,
        quantidade: apiNum(qtds[l.ordem] || "0"),
        ...(avarias[l.ordem]?.trim() ? { avaria: avarias[l.ordem].trim() } : {}),
        ...(l.controla_lote && q > 0
          ? { lote: loteDe(l).lote, validade: loteDe(l).validade || undefined, fabricacao: loteDe(l).fabricacao || undefined }
          : {}),
      };
    });

  const mapearErrosApi = (e: unknown, listaEnviada: readonly LinhaRecebimento[], padrao: string): ErroEnvioRecebimento => {
    const msg = msgErro(e, padrao);
    const porOrdem: Record<number, ErrosLinhaRecebimento> = {};
    const gerais: ErrosGeraisRecebimento = {};
    let primeiro: ErroEnvioRecebimento = { mensagem: msg };

    if (e instanceof ApiError) {
      for (const [k, texto] of Object.entries(e.fields)) {
        const m = /^itens\.(\d+)\.(quantidade|lote|validade|fabricacao|avaria)$/.exec(k);
        if (m) {
          const idx = Number(m[1]);
          const campo = m[2] as keyof ErrosLinhaRecebimento;
          const linha = listaEnviada[idx];
          if (linha) {
            porOrdem[linha.ordem] = { ...porOrdem[linha.ordem], [campo]: texto };
            if (primeiro.ordem === undefined && primeiro.campo === undefined) {
              primeiro = { ordem: linha.ordem, campo, mensagem: texto };
            }
          }
        } else if (k === "nfe_numero" || k === "observacao") {
          gerais[k] = texto;
          if (primeiro.ordem === undefined && primeiro.campo === undefined) {
            primeiro = { campo: k, mensagem: texto };
          }
        }
      }
    }
    setErrosPorOrdem(porOrdem);
    setErrosGerais(gerais);
    setErro(msg);
    return primeiro;
  };

  const limparEstado = (descartarRascunho = true) => {
    seqRef.current += 1;
    if (descartarRascunho && chave) apagar("sessao", chave);
    setQtds({});
    setAvarias({});
    setConferido(null);
    setCodigo("");
    setLotes({});
    setNfe("");
    setObs("");
    setUltimoLido(null);
    setErro("");
    setErrosPorOrdem({});
    setErrosGerais({});
    setFeito(null);
    setFotosEnviadas(0);
    setErroFotos("");
    setFotos((atual) => {
      limparUrlsFotos(atual);
      return [];
    });
  };

  const fechar = (descartarRascunho = true) => {
    limparEstado(descartarRascunho);
    onClose();
  };

  // YT-10: confirma a contagem (não grava nada) e mostra as divergências
  const confirmarContagem = async (): Promise<{ ok: true; conferencia: ConferenciaResultado } | { ok: false; erro: ErroEnvioRecebimento }> => {
    if (contados.length === 0) {
      const mensagem = "Informe a contagem de pelo menos um item (zero, se não recebido).";
      setErro(mensagem);
      return { ok: false, erro: { mensagem } };
    }
    const idAtual = compraId;
    const seq = ++seqRef.current;
    const enviados = escolhidos;
    setEnviando(true);
    setErro("");
    setErrosPorOrdem({});
    setErrosGerais({});
    try {
      const res = await api.call(
        api.client.POST("/compras-produtos/{id}/recebimentos/conferir", {
          params: { path: { id: idAtual } },
          body: { itens: itensDaContagem(enviados) },
        }),
      );
      if (compraIdRef.current !== idAtual || seqRef.current !== seq) {
        return { ok: false, erro: { mensagem: "" } };
      }
      setConferido(res);
      return { ok: true, conferencia: res };
    } catch (e) {
      if (compraIdRef.current !== idAtual || seqRef.current !== seq) {
        return { ok: false, erro: { mensagem: "" } };
      }
      const detalhe = mapearErrosApi(e, enviados, "Não foi possível conferir a contagem");
      toast(detalhe.mensagem, "erro");
      return { ok: false, erro: detalhe };
    } finally {
      if (compraIdRef.current === idAtual && seqRef.current === seq) setEnviando(false);
    }
  };

  const enviar = async (
    restante: boolean,
  ): Promise<{ ok: true; recebimento: RecebimentoFeito } | { ok: false; cancelado?: boolean; erro?: ErroEnvioRecebimento }> => {
    if (!restante && escolhidos.length === 0) {
      const mensagem = "Informe a quantidade de pelo menos um item.";
      setErro(mensagem);
      return { ok: false, erro: { mensagem } };
    }
    const idAtual = compraId;
    const seq = ++seqRef.current;
    const enviados = restante ? linhas.filter((l) => l.recebivel) : escolhidos;
    setEnviando(true);
    setErro("");
    setErrosPorOrdem({});
    setErrosGerais({});
    try {
      const r = await comGerente((codigo_gerente) =>
        api.call(
          api.client.POST("/compras-produtos/{id}/recebimentos", {
            params: { path: { id: idAtual } },
            body: {
              restante,
              nfe_numero: nfe,
              observacao: obs,
              codigo_gerente,
              itens: restante ? [] : itensDaContagem(enviados),
            },
          }),
        ),
      );
      if (compraIdRef.current !== idAtual || seqRef.current !== seq) {
        return { ok: false, cancelado: true };
      }
      if (!r) return { ok: false, cancelado: true };

      // Fotos de avaria (desenho confere.webp): anexadas à compra pelo endpoint existente /anexos.
      let okFotos = 0;
      let falhaFoto = "";
      const fotosParaEnviar = [...fotosRef.current];
      if (fotosParaEnviar.length > 0) {
        for (let i = 0; i < fotosParaEnviar.length; i++) {
          try {
            const arq = await prepararFotoAvaria(fotosParaEnviar[i].arquivo, r.codigo, i);
            await api.upload(`/anexos?entidade=compra&entidade_id=${idAtual}`, arq);
            okFotos += 1;
          } catch (ef) {
            falhaFoto = msgErro(ef, "Não foi possível anexar a foto da avaria.");
          }
        }
      }

      if (compraIdRef.current !== idAtual || seqRef.current !== seq) {
        return { ok: false, cancelado: true };
      }
      if (chave) apagar("sessao", chave);
      invalidar(idAtual);
      setFotosEnviadas(okFotos);
      setErroFotos(falhaFoto);
      setFeito(r);
      return { ok: true, recebimento: r };
    } catch (e) {
      if (compraIdRef.current !== idAtual || seqRef.current !== seq) {
        return { ok: false, cancelado: true };
      }
      const detalhe = mapearErrosApi(e, enviados, "Não foi possível registrar o recebimento");
      toast(detalhe.mensagem, "erro");
      return { ok: false, erro: detalhe };
    } finally {
      if (compraIdRef.current === idAtual && seqRef.current === seq) setEnviando(false);
    }
  };

  return {
    info,
    linhas,
    fotoDaLinha,
    cega,
    embalagensComErro,
    qtds,
    setQtds,
    alterarQtd,
    lotes,
    setLotes,
    loteDe,
    alterarLote,
    avarias,
    setAvarias,
    alterarAvaria,
    conferido,
    setConferido,
    codigo,
    setCodigo,
    nfe,
    setNfe,
    obs,
    setObs,
    ultimoLido,
    setUltimoLido,
    fotos,
    adicionarFotos,
    removerFoto,
    fotosEnviadas,
    erroFotos,
    erro,
    setErro,
    errosPorOrdem,
    errosGerais,
    enviando,
    gerenteNode,
    feito,
    escolhidos,
    contados,
    sujo,
    lerCodigo,
    aplicarCandidato,
    confirmarContagem,
    enviar,
    limparEstado,
    fechar,
  };
}

export type EstadoRecebimentoCompra = ReturnType<typeof useRecebimentoCompra>;
