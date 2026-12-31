import { msgErroSimples } from "../../lib/erro";
import { type Schemas } from "@nitrous/api-client";
import { FileCode } from "@phosphor-icons/react";
import { lazy, Suspense } from "react";
import { useAcaoUnicaDaTela, useEstadoDaTela } from "../../lib/estado-da-tela";
import { useModoUI } from "../../shell/modo-ui";
import { AreaDeSoltar } from "../../ui/AreaDeSoltar";
import { Modal, Spinner, Switch, useToast } from "../../ui/ui";
import { enviarXMLs, ResultadoImportacao } from "./ImportarXML";
import { contagem } from "../../lib/format";

type Resultado = Schemas["ImportacaoNFSeResultado"];
type Sentido = "tomada" | "emitida";

const MAX_ENVIO = 50;
const MAX_XML = 5 << 20;
const MAX_ZIP = 50 << 20;

const TEXTOS: Record<Sentido, { titulo: string; ajuda: string }> = {
  tomada: { titulo: "Importar NFS-e de serviços", ajuda: "XMLs das NFS-e de serviços que a empresa contratou (a loja é a tomadora). Elas entram em Notas de compras." },
  emitida: { titulo: "Importar XMLs de NFS-e", ajuda: "XMLs das NFS-e que a empresa emitiu em outro sistema (a loja é a prestadora). Elas entram na lista de notas de serviços, já aprovadas." },
};

const ImportarNfseFolhaCelular = lazy(() => import("./celular/ImportarNfseFolhaCelular"));

/** Janela de importação de XML de NFS-e (padrão nacional): arquivos .xml avulsos ou em vários, ou um .zip. O envio começa ao escolher. */
export function ImportarNFSeModal({ open, onClose, sentido, onImportado }: { open: boolean; onClose: () => void; sentido: Sentido; onImportado: () => void }) {
  const toast = useToast();
  const celular = useModoUI() === "celular";
  const chave = `importar-nfse:${sentido}`;
  const [res, setRes] = useEstadoDaTela<Resultado | null>(`${chave}:res`, null);
  const [clientes, setClientes] = useEstadoDaTela(`${chave}:clientes`, true);
  const t = TEXTOS[sentido];

  const { executar: enviar, ocupado: enviando } = useAcaoUnicaDaTela(`${chave}:enviar`, async (lista: FileList | File[] | null) => {
    const arquivos = Array.from(lista ?? []);
    if (arquivos.length === 0) return;
    if (arquivos.some((f) => !/\.(xml|zip)$/i.test(f.name))) return void toast("Selecione arquivos .xml ou .zip.", "erro");
    if (arquivos.length > MAX_ENVIO) return void toast(`Envie até ${MAX_ENVIO} arquivos por vez.`, "erro");
    if (arquivos.some((f) => f.size > (/\.zip$/i.test(f.name) ? MAX_ZIP : MAX_XML))) return void toast("Cada XML pode ter até 5 MB e cada .zip até 50 MB.", "erro");
    try {
      const r = await enviarXMLs<Resultado>(`/fiscal/nfse/importar-xml?sentido=${sentido}${sentido === "emitida" ? `&clientes=${clientes}` : ""}`, arquivos);
      setRes(r);
      if (r.importadas > 0) onImportado();
      toast(`${contagem(r.importadas, "importada", "importadas")}${r.duplicadas ? ` · ${contagem(r.duplicadas, "já existia", "já existiam")}` : ""}${r.erros ? ` · ${r.erros} com erro` : ""}`, r.erros ? "erro" : undefined);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível enviar os arquivos."), "erro");
    }
  });
  const fechar = () => {
    setRes(null);
    onClose();
  };

  const corpo = (
    <>
      <p className="muted" style={{ marginTop: 0 }}>
        {t.ajuda}
      </p>
      {sentido === "emitida" && (
        <div className="cfg-row">
          <div>
            <b>Cadastrar cliente que faltar</b>
            <small>O tomador da nota que não está cadastrado é criado a partir dos dados do XML.</small>
          </div>
          <Switch checked={clientes} onChange={setClientes} label="Cadastrar cliente que faltar" />
        </div>
      )}
      <AreaDeSoltar
        className="fis-drop"
        multiplo
        aceita=".xml,.zip,text/xml,application/xml,application/zip"
        desabilitado={enviando}
        style={{ minHeight: 44 }}
        onArquivos={(lista) => void enviar(lista)}
        testid="area-importar-nfse"
        testidArquivo="arquivos-nfse"
      >
        {enviando ? <Spinner label="Enviando" /> : <FileCode className="ic" style={{ width: 28, height: 28 }} />}
        <b>{enviando ? "Enviando…" : "Solte os arquivos aqui ou toque para selecionar"}</b>
        Arquivos .xml avulsos ou um .zip com vários XMLs. Até {MAX_ENVIO} arquivos por vez (XML de até 5 MB, .zip de até 50 MB, no máximo 100 XMLs).
      </AreaDeSoltar>
      {res && <ResultadoImportacao r={res} />}
    </>
  );

  if (celular) {
    if (!open) return null;
    return (
      <Suspense fallback={null}>
        <ImportarNfseFolhaCelular open={open} titulo={t.titulo} onFechar={fechar} temResultado={!!res} enviando={enviando}>
          {corpo}
        </ImportarNfseFolhaCelular>
      </Suspense>
    );
  }

  return (
    <Modal
      open={open}
      onClose={fechar}
      title={t.titulo}
      wide
      footer={
        <button className="btn primary" onClick={fechar} data-testid="fechar-importar-nfse">
          {res ? "Concluir" : "Cancelar"}
        </button>
      }
    >
      {corpo}
    </Modal>
  );
}
