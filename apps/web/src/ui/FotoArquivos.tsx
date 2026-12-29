// Foto e arquivos escolhidos num formulário, enviados só ao salvar (cadastro de pessoa e de funcionário). Anexos já gravados são o
// componente `Anexos`; aqui ficam os que ainda estão no aparelho.
import { Camera, Paperclip, X } from "@phosphor-icons/react";

type Props = {
  /** Sem `foto` o bloco é só de arquivos. */
  foto?: { previa?: string | null; rotulo: string; escolher: (f: File | null) => void };
  /** Sem `arquivos` o bloco é só de foto. */
  arquivos?: { dica: string; pendentes: File[]; mudar: (l: File[]) => void };
};

export function FotoArquivos({ foto, arquivos }: Props) {
  return (
    <>
      <div className="drops" style={foto && arquivos ? undefined : { gridTemplateColumns: foto ? "120px" : "1fr" }}>
        {foto && (
          <label className="photo">
            {foto.previa ? <img src={foto.previa} alt="" /> : <Camera className="ic" />}
            <span>{foto.rotulo}</span>
            <input type="file" accept="image/*" hidden onChange={(e) => foto.escolher(e.target.files?.[0] ?? null)} data-testid="escolher-foto" />
          </label>
        )}
        {arquivos && (
          <label className="drop">
            <Paperclip className="ic" />
            <div>
              <b>Selecione arquivos para anexar</b>
              <small>{arquivos.dica}</small>
            </div>
            <input type="file" multiple hidden onChange={(e) => arquivos.mudar([...arquivos.pendentes, ...Array.from(e.target.files ?? [])])} data-testid="escolher-arquivos" />
          </label>
        )}
      </div>
      {arquivos && arquivos.pendentes.length > 0 && (
        <ul className="mini-list" style={{ marginTop: 10 }}>
          {arquivos.pendentes.map((a, i) => (
            <li key={i} style={{ gridTemplateColumns: "1fr auto" }}>
              <span>{a.name}</span>
              <button className="icon-btn rm" type="button" onClick={() => arquivos.mudar(arquivos.pendentes.filter((_, j) => j !== i))} aria-label="Remover">
                <X className="ic" />
              </button>
            </li>
          ))}
        </ul>
      )}
    </>
  );
}
