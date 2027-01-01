// No celular, as janelas dos relatórios (agendar envio, salvar) viram folha; o miolo e os botões são os mesmos da janela.
import { Folha, type FolhaProps } from "../../../ui/celular/Folha";
import "./relatorios-celular.css";

export default function CaixaCelular(p: FolhaProps) {
  return <Folha {...p} />;
}
