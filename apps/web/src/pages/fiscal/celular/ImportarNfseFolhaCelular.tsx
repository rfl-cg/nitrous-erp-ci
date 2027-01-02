// Folha de importação de XML de NFS-e no celular (CEL-15B).
import type { ReactNode } from "react";
import { Folha } from "../../../ui/celular/Folha";
import { Button } from "../../../ui/ui";
import "./cel-15b.css";

export default function ImportarNfseFolhaCelular({
  open, titulo, onFechar, temResultado, enviando, children,
}: {
  open: boolean;
  titulo: string;
  onFechar: () => void;
  temResultado: boolean;
  enviando: boolean;
  children: ReactNode;
}) {
  return (
    <Folha
      aberta={open}
      titulo={titulo}
      onFechar={onFechar}
      rodape={
        <div className="f15b-acoes" style={{ width: "100%" }}>
          <Button type="button" className="cel-bt primary alto" onClick={onFechar} data-testid="fechar-importar-nfse">
            {enviando ? "Fechar" : temResultado ? "Concluir" : "Cancelar"}
          </Button>
        </div>
      }
    >
      <div className="f15b-folha f15b-form">
        {enviando && <p className="f15b-mudo" role="status">O envio já começou e continua mesmo se esta janela for fechada. O resultado aparece em um aviso.</p>}
        {children}
      </div>
    </Folha>
  );
}
