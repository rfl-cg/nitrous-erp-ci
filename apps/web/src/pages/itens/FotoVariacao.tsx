import { Camera, Image, Trash } from "@phosphor-icons/react";
import { useUrlLocal } from "../../lib/imagem";
import { useImagem } from "./comum";
import "./foto-variacao.css";

/**
 * Foto de uma variação (CEL-09B), no computador e no celular. Sem foto própria, mostra a do produto e diz isso;
 * excluir a própria volta para a do produto. A gravação é da tela do cadastro.
 */
export function FotoVariacao({ nome, fotoId, propria, pendente, ocupada, podeEditar, aoEscolher, aoExcluir }: {
  /** nome da variação, para o leitor de tela */
  nome: string;
  /** a foto à vista: a própria ou, sem ela, a do produto */
  fotoId?: string | null;
  propria: boolean;
  /** escolhida e ainda não enviada: a variação nova só recebe a foto depois de salva */
  pendente?: File;
  ocupada: boolean;
  podeEditar: boolean;
  aoEscolher: (arquivo: File) => void;
  aoExcluir: () => void;
}) {
  const salva = useImagem(pendente ? null : fotoId);
  const local = useUrlLocal(pendente ?? null);
  const url = pendente ? local : salva;
  const tem = propria || !!pendente;
  const rotulo = `${tem ? "Alterar" : "Adicionar"} foto da variação ${nome}`;
  const miniatura = url ? <img src={url} alt="" /> : <Image aria-hidden="true" className="ic" />;
  return (
    <span className="fv" data-testid="foto-variacao" data-propria={tem ? "1" : "0"}>
      {podeEditar ? (
        <label className={`fv-foto ${ocupada ? "ocupada" : ""}`} title={rotulo}>
          {miniatura}
          <Camera aria-hidden="true" className="ic fv-marca" />
          <input
            type="file"
            accept="image/*"
            className="sr-only"
            aria-label={rotulo}
            disabled={ocupada}
            onChange={(e) => {
              const arquivo = e.target.files?.[0];
              e.target.value = "";
              if (arquivo) aoEscolher(arquivo);
            }}
          />
        </label>
      ) : (
        <span className="fv-foto">{miniatura}</span>
      )}
      {tem && podeEditar ? (
        <button type="button" className="icon-btn rm" aria-label={`Excluir a foto da variação ${nome}`} disabled={ocupada} onClick={aoExcluir}>
          <Trash className="ic" />
        </button>
      ) : (
        !tem && fotoId && <small className="fv-origem">Foto do produto</small>
      )}
    </span>
  );
}
