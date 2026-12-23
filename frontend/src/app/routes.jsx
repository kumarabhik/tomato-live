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
import { PlannedPage } from "./PlannedPage.jsx";
import { OpsLookupPage } from "../features/operations/OpsLookupPage.jsx";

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
        children: [{ path: "/kitchen", element: <PlannedPage role="restaurant" /> }],
      },
      {
        element: <RequireRole roles={["rider"]} />,
        children: [{ path: "/rider", element: <PlannedPage role="rider" /> }],
      },
      {
        element: <RequireRole roles={["admin"]} />,
        children: [
          { path: "/ops", element: <OpsLookupPage /> },
          { path: "/ops/orders/:id", element: <OrderPage operator /> },
        ],
      },
      { path: "*", element: <NotFoundPage /> },
    ],
  },
];
