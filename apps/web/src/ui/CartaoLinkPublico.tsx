// DUP-89: o cartão das páginas públicas (pedido e DANFE) quando o link em si não serve (`linkSemDocumento`: 404, 410 ou 422).
// 404 (e o token cortado, 422: o 400 só por defesa): «Link não encontrado» com o texto da página, como sempre foi. 410: «Link expirado» com a mensagem da API
// (`mensagemPublica`: o `detail` ou «Este link expirou…»). As outras falhas não chegam aqui: são `ErroCarregar` com «Tentar de novo».
import { ehStatus } from "../lib/erro";

export function CartaoLinkPublico({ erro, texto }: { erro: unknown; texto: string }) {
  const expirou = ehStatus(erro, 410);
  return (
    <div className="empty-card">
      <h3>{expirou ? "Link expirado" : "Link não encontrado"}</h3>
      <p>{expirou ? erro.message : texto}</p>
    </div>
  );
}
