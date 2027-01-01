// Folha de NFS-e recebida no celular (CEL-15B): pergunta antes de fechar se houve digitação, usa alvos de 44 px e 16 px.
import type { ReactNode } from "react";
import { Folha } from "../../../ui/celular/Folha";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { Button } from "../../../ui/ui";
import "./cel-15b.css";

export default function NfseRecebidaFolhaCelular({
  open, sujo, salvando, podeLancar, podeConfirmar, onFechar, onLancar, children,
}: {
  open: boolean;
  sujo: boolean;
  salvando: boolean;
  podeLancar: boolean;
  podeConfirmar: boolean;
  onFechar: () => void;
  onLancar: () => void;
  children: ReactNode;
}) {
  const pergunta = useFecharComPergunta(sujo && !salvando, onFechar);
  return (
    <>
      <Folha
        aberta={open}
        titulo="NFS-e recebida"
        onFechar={pergunta.pedir}
        rodape={
          <div className="f15b-acoes" style={{ width: "100%" }}>
            <Button type="button" className="cel-bt alto" onClick={pergunta.pedir}>
              Fechar
            </Button>
            {podeLancar && (
              <Button
                type="button"
                className="cel-bt primary alto"
                carregando={salvando}
                disabled={salvando || !podeConfirmar}
                onClick={onLancar}
                data-testid="lancar-conta-pagar-nfse"
              >
                Lançar conta a pagar
              </Button>
            )}
          </div>
        }
      >
        <span ref={pergunta.ref} hidden />
        <div className="f15b-folha">{children}</div>
      </Folha>
      {pergunta.node}
    </>
  );
}
