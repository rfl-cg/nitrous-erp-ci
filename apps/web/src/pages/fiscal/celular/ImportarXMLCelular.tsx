// Importar XML no celular (CEL-15A, molde de conferir documento): o que cadastrar junto, a escolha dos arquivos e o resultado.
// Campos, envio e resultado são os da tela do computador (`../ImportarXML`). A conferência de um documento de compra (desenho
// `xml`) é o modo XML da compra, em `pages/estoque/celular/CompraFormCelular`.
import { Link, useNavigate, useRouter } from "@tanstack/react-router";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import type { Modelo } from "../comum";
import { CorpoImportarXML, useImportarXML } from "../ImportarXML";
import "./fiscal-celular.css";

export default function ImportarXMLCelular({ modelo }: { modelo: Modelo }) {
  const x = useImportarXML(modelo);
  const nav = useNavigate();
  const router = useRouter();
  const voltar = () => (x.origem ? void nav({ to: x.origem.voltar }) : router.history.canGoBack() ? router.history.back() : void nav({ to: "/fiscal/notas-compras" }));
  return (
    <div className="fis-cel fis-cel-xml">
      <Tela nome="importar-xml" testid="importar-xml-celular" topo={<Topo titulo="Importar XML" aoVoltar={voltar} />}>
        <CorpoImportarXML x={x} toque />
        {x.origem && (
          <Link to={x.origem.voltar} className="btn cel-bt alto">
            Voltar para a lista
          </Link>
        )}
      </Tela>
    </div>
  );
}
