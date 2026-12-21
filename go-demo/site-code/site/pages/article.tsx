import Faq from "@site/components/Faq";

export default function FirstArticle() {
  return (
    <div className="space-y-4">
      <p>A sofa is picked by three things.</p>
      <Faq items={[{ q: "Which fabric?", a: "The one you can wash." }]} />
      <p>Fabric matters more than colour.</p>
    </div>
  );
}
