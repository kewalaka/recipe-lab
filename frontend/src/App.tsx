import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createBrowserRouter, Navigate, RouterProvider } from 'react-router-dom';
import Layout from './Layout';
import RecipeList from './RecipeList';
import RecipeDetail from './RecipeDetail';
import TabletUIPrototypePage from './prototype/TabletUIPrototypePage';

const queryClient = new QueryClient();

const router = createBrowserRouter([
  {
    path: '/',
    element: <Navigate to="/prototype/tablet-ui?variant=A" replace />,
  },
  {
    path: '/prototype/tablet-ui',
    element: <TabletUIPrototypePage />,
  },
  {
    path: '/scaffold',
    element: <Layout />,
    children: [
      {
        path: '/scaffold',
        element: <RecipeList />,
      },
      {
        path: '/scaffold/recipes/:id',
        element: <RecipeDetail />,
      },
    ],
  },
]);

function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  );
}

export default App;
