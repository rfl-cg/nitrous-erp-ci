// CEL-09B: cadastro de produto e de serviço no celular, em partes (desenho produto-editar.webp). Só arruma na tela o que o
// `ItemForm` entrega: os campos, a validação e a gravação são os mesmos do computador.
import { Barcode, Camera, DotsThreeVertical, FloppyDisk, Image } from "@phosphor-icons/react";
import { useRef, useState, type ReactNode } from "react";
import { useUrlLocal } from "../../../lib/imagem";
import { FolhaDeAcoes, Folha } from "../../../ui/celular/Folha";
import { FormularioPartes, type Parte } from "../../../ui/celular/FormularioPartes";
import { Leitor } from "../../../ui/celular/Leitor";
import { Button } from "../../../ui/ui";
import { useImagem } from "../comum";
import "./itens-celular.css";
import "./item-form-celular.css";

export type ItemFormCelularProps = {
  /** nome da tela para o «voltar» devolver a rolagem */
  nome: string;
  titulo: string;
  subtitulo?: string;
  aoVoltar: () => void;
  /** só no cadastro novo */
  aoSalvarENovo?: () => Promise<unknown>;
  aoSalvar: () => Promise<unknown>;
  salvando: boolean;
  /** «Salvar produto» ou «Salvar serviço», como no computador. */
  rotuloSalvar: string;
  atual: string;
  aoMudarParte: (parte: string) => void;
  /** A primeira parte («dados») é montada aqui: foto, campos, leitura do código e o restante. */
  partes: readonly Parte[];
  foto: {
    id?: string | null;
    arquivo?: File;
    podeEnviar: boolean;
    aoEnviar: (arquivos: File[]) => void;
    aoGerenciar: () => void;
  };
  aoLerCodigo?: (codigo: string) => void;
  dadosInicio: ReactNode;
  dadosFim: ReactNode;
  aviso?: ReactNode;
  saida: { node: ReactNode };
};

function FotoDoTopo({ foto }: { foto: ItemFormCelularProps["foto"] }) {
  const salva = useImagem(foto.id);
  const local = useUrlLocal(foto.arquivo ?? null);
  const url = salva ?? local;
  const tem = !!(foto.id || foto.arquivo);
  const entrada = useRef<HTMLInputElement>(null);
  return (
    <div className="itf-foto">
      <span className="itf-foto-quadro">{url ? <img src={url} alt="Foto principal" /> : <Image aria-hidden="true" />}</span>
      {foto.podeEnviar && (
        <Button type="button" className="cel-bt" onClick={() => (tem ? foto.aoGerenciar() : entrada.current?.click())}>
          <Camera aria-hidden="true" className="ic" />
          {tem ? "Alterar foto" : "Adicionar foto"}
        </Button>
      )}
      <input ref={entrada} type="file" accept="image/*" multiple hidden onChange={(e) => (foto.aoEnviar(Array.from(e.target.files ?? [])), (e.target.value = ""))} data-testid="foto-topo" />
    </div>
  );
}

export default function ItemFormCelular({ nome, titulo, subtitulo, aoVoltar, aoSalvarENovo, aoSalvar, salvando, rotuloSalvar, atual, aoMudarParte, partes, foto, aoLerCodigo, dadosInicio, dadosFim, aviso, saida }: ItemFormCelularProps) {
  const [mais, setMais] = useState(false);
  const [lendo, setLendo] = useState(false);
  const comDados = partes.map((p) =>
    p.id !== "dados"
      ? p
      : {
          ...p,
          conteudo: (
            <>
              {aviso}
              <FotoDoTopo foto={foto} />
              <div className="itf-grade">{dadosInicio}</div>
              {aoLerCodigo && (
                <Button type="button" className="cel-bt largo" onClick={() => setLendo(true)}>
                  <Barcode aria-hidden="true" className="ic" />
                  Ler código de barras
                </Button>
              )}
              {dadosFim}
            </>
          ),
        },
  );
  return (
    <div className="it-cel itf-cel view-form" data-testid="item-form-celular">
      <FormularioPartes
        nome={nome}
        titulo={titulo}
        subtitulo={subtitulo}
        aoVoltar={aoVoltar}
        acoes={aoSalvarENovo ? [{ rotulo: "Mais ações", icone: DotsThreeVertical, abre: "dialog", aoTocar: () => setMais(true) }] : undefined}
        partes={comDados}
        atual={atual}
        aoMudar={aoMudarParte}
        aoSalvar={aoSalvar}
        salvando={salvando}
        rotuloSalvar={rotuloSalvar}
        testidSalvar="salvar"
        saida={saida}
      />
      {aoSalvarENovo && (
        <FolhaDeAcoes aberta={mais} onFechar={() => setMais(false)} acoes={[{ rotulo: "Salvar e novo", icone: FloppyDisk, aoTocar: () => void aoSalvarENovo() }]} />
      )}
      {aoLerCodigo && (
        <Folha aberta={lendo} titulo="Ler código de barras" onFechar={() => setLendo(false)}>
          <Leitor
            aoLer={(codigo) => {
              setLendo(false);
              aoLerCodigo(codigo);
            }}
          />
        </Folha>
      )}
    </div>
  );
}
