import { Navigate } from "react-router";
import { AppShell } from "../components/AppShell.jsx";
import { RequireRole } from "../features/auth/RequireRole.jsx";
import { useSession, ROLE_HOME } from "../features/auth/session.js";
import { WelcomePage } from "./WelcomePage.jsx";
import { NotFoundPage } from "./NotFoundPage.jsx";
import { LoginPage } from "../features/auth/LoginPage.jsx";
import { DemoAccessPage } from "../features/auth/DemoAccessPage.jsx";
import { BrowsePage } from "../features/customer/BrowsePage.jsx";
import { RestaurantPage } from "../features/customer/RestaurantPage.jsx";
import { CheckoutPage } from "../features/customer/CheckoutPage.jsx";
import { OrdersPage } from "../features/customer/OrdersPage.jsx";
import { OrderPage } from "../features/customer/OrderPage.jsx";
import { lazy, Suspense } from "react";
import { Loading } from "../components/data.jsx";

// Role workspaces load on demand, so customers never download the operations
// code (maps layers, H3) they cannot use.
const named = (load, name) => lazy(() => load().then((m) => ({ default: m[name] })));
const KitchenPage = named(() => import("../features/kitchen/KitchenPage.jsx"), "KitchenPage");
const RiderPage = named(() => import("../features/rider/RiderPage.jsx"), "RiderPage");
const ControlTowerPage = named(() => import("../features/ops/ControlTowerPage.jsx"), "ControlTowerPage");
const OpsOrdersPage = named(() => import("../features/ops/OpsOrdersPage.jsx"), "OpsOrdersPage");
const OpsRidersPage = named(() => import("../features/ops/OpsRidersPage.jsx"), "OpsRidersPage");
const SurgePage = named(() => import("../features/ops/SurgePage.jsx"), "SurgePage");
const HealthPage = named(() => import("../features/ops/HealthPage.jsx"), "HealthPage");
// Public showcase (F3): live demo pages and recorded evidence. No role guard:
// the live pages act only with demo tokens the evaluator hook issued, and the
// evidence pages are static documents.
const ShowcaseHome = named(() => import("../features/showcase/ShowcaseHome.jsx"), "ShowcaseHome");
const TourPage = named(() => import("../features/showcase/TourPage.jsx"), "TourPage");
const ScenariosPage = named(() => import("../features/showcase/ScenariosPage.jsx"), "ScenariosPage");
const EvidencePage = named(() => import("../features/evidence/EvidencePage.jsx"), "EvidencePage");
const ResearchPage = named(() => import("../features/evidence/ResearchPage.jsx"), "ResearchPage");
const page = (el) => <Suspense fallback={<Loading rows={3} label="Loading workspace" />}>{el}</Suspense>;

function Home() {
  const session = useSession((s) => s.session);
  return session ? <Navigate to={ROLE_HOME[session.role] || "/"} replace /> : <WelcomePage />;
}

export const routes = [
  {
    element: <AppShell />,
    children: [
      { path: "/", element: <Home /> },
      { path: "/login", element: <LoginPage /> },
      { path: "/demo", element: <DemoAccessPage /> },
      { path: "/showcase", element: page(<ShowcaseHome />) },
      { path: "/showcase/journey", element: page(<TourPage />) },
      { path: "/showcase/scenarios", element: page(<ScenariosPage />) },
      { path: "/showcase/engineering", element: page(<EvidencePage />) },
      { path: "/showcase/research", element: page(<ResearchPage />) },
      {
        element: <RequireRole roles={["customer"]} />,
        children: [
          { path: "/customer", element: <BrowsePage /> },
          { path: "/customer/r/:slug", element: <RestaurantPage /> },
          { path: "/customer/checkout", element: <CheckoutPage /> },
          { path: "/customer/orders", element: <OrdersPage /> },
          { path: "/customer/orders/:id", element: <OrderPage /> },
        ],
      },
      {
        element: <RequireRole roles={["restaurant"]} />,
        children: [{ path: "/kitchen", element: page(<KitchenPage />) }],
      },
      {
        element: <RequireRole roles={["rider"]} />,
        children: [{ path: "/rider", element: page(<RiderPage />) }],
      },
      {
        element: <RequireRole roles={["admin"]} />,
        children: [
          { path: "/ops", element: page(<ControlTowerPage />) },
          { path: "/ops/orders", element: page(<OpsOrdersPage />) },
          { path: "/ops/riders", element: page(<OpsRidersPage />) },
          { path: "/ops/surge", element: page(<SurgePage />) },
          { path: "/ops/health", element: page(<HealthPage />) },
          { path: "/ops/orders/:id", element: <OrderPage operator /> },
        ],
      },
      { path: "*", element: <NotFoundPage /> },
    ],
  },
];
