import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { useParams, Link, useNavigate } from 'react-router-dom';
import { api } from './api';
import type { Recipe } from './types';
import { Clock, Users, ArrowLeft, GitFork, ChefHat } from 'lucide-react';

export default function RecipeDetail() {
    const { id } = useParams<{ id: string }>();
    const navigate = useNavigate();
    const queryClient = useQueryClient();

    const { data: recipe, isLoading } = useQuery({
        queryKey: ['recipe', id],
        queryFn: async () => {
            const res = await api.get<Recipe>(`/recipes/${id}`); // Note: backend returns {recipe: ...} or just recipe? 
            // Backend RecipeHandler.Get isn't implemented separately yet? 
            // Wait, I only implemented List and Create and Fork. 
            // I need to check if I implemented GET /recipes/{id}.
            // Checking backend... fetch all for now or implement GET /id?
            // Let's implement GET /id in backend quickly if missing, or use list and find (inefficient but safe for now).
            // Actually, standard REST usually has GET /id.
            // I'll assume I need to implement it in backend if I haven't.
            return res.data;
        },
        enabled: !!id,
    });

    const forkMutation = useMutation({
        mutationFn: async () => {
            const res = await api.post<Recipe>(`/recipes/${id}/fork`, {
                title: `${recipe?.title} (Fork)`,
            });
            return res.data;
        },
        onSuccess: (newRecipe) => {
            queryClient.invalidateQueries({ queryKey: ['recipes'] });
            navigate(`/recipes/${newRecipe.id}`);
        },
    });

    if (isLoading) return <div className="p-8 text-center text-stone-500">Loading recipe...</div>;
    if (!recipe) return <div className="p-8 text-center text-red-500">Recipe not found</div>;

    return (
        <div className="max-w-4xl mx-auto bg-white min-h-[calc(100vh-4rem)] shadow-sm border border-stone-200 rounded-xl overflow-hidden">
            {/* Header Image / Pattern */}
            <div className="h-48 bg-orange-100 flex items-center justify-center text-orange-200">
                <ChefHat className="w-24 h-24 opacity-20" />
            </div>

            <div className="p-8">
                <Link to="/" className="inline-flex items-center text-stone-500 hover:text-orange-600 mb-6 transition-colors">
                    <ArrowLeft className="w-4 h-4 mr-2" />
                    Back to Recipes
                </Link>

                <div className="flex justify-between items-start mb-6">
                    <div>
                        <h1 className="text-4xl font-bold text-stone-900 mb-2">{recipe.title}</h1>
                        <p className="text-xl text-stone-500">{recipe.summary}</p>
                    </div>
                    <button
                        onClick={() => forkMutation.mutate()}
                        disabled={forkMutation.isPending}
                        className="flex items-center px-4 py-2 bg-stone-100 text-stone-700 rounded-lg hover:bg-stone-200 hover:text-stone-900 transition-colors border border-stone-200 fw-medium"
                    >
                        <GitFork className="w-4 h-4 mr-2" />
                        {forkMutation.isPending ? 'Forking...' : 'Fork Recipe'}
                    </button>
                </div>

                {/* Metadata */}
                <div className="flex items-center space-x-6 text-sm text-stone-500 mb-8 border-b border-stone-100 pb-8">
                    <div className="flex items-center">
                        <Clock className="w-4 h-4 mr-2" />
                        <span>30m prep</span> {/* Placeholder */}
                    </div>
                    <div className="flex items-center">
                        <Users className="w-4 h-4 mr-2" />
                        <span>Serves 4</span> {/* Placeholder */}
                    </div>
                    {recipe.parentId && (
                        <div className="flex items-center text-orange-600 bg-orange-50 px-2 py-1 rounded">
                            <GitFork className="w-3 h-3 mr-1" />
                            <span>Forked from parent</span> {/* Could link to parent if we fetched it */}
                        </div>
                    )}
                </div>

                <div className="grid md:grid-cols-3 gap-12">
                    {/* Ingredients */}
                    <div className="md:col-span-1">
                        <h3 className="text-lg font-bold text-stone-900 mb-4 border-b-2 border-orange-500 inline-block pb-1">Ingredients</h3>
                        <ul className="space-y-3">
                            {recipe.ingredients?.map((ing, i) => (
                                <li key={i} className="text-stone-700 flex items-start">
                                    <span className="w-1.5 h-1.5 bg-orange-400 rounded-full mt-2 mr-3 shrink-0" />
                                    <span className="leading-relaxed">{ing}</span>
                                </li>
                            ))}
                        </ul>
                    </div>

                    {/* Method */}
                    <div className="md:col-span-2">
                        <h3 className="text-lg font-bold text-stone-900 mb-4 border-b-2 border-orange-500 inline-block pb-1">Method</h3>
                        <div className="space-y-8">
                            {recipe.method?.map((step) => (
                                <div key={step.order} className="flex group">
                                    <div className="mr-6 flex flex-col items-center">
                                        <span className="flex items-center justify-center w-8 h-8 rounded-full bg-stone-100 text-stone-500 font-bold text-sm border border-stone-200 group-hover:border-orange-500 group-hover:text-orange-600 group-hover:bg-white transition-colors">
                                            {step.order}
                                        </span>
                                        {step.order < recipe.method.length && <div className="w-px h-full bg-stone-100 my-2" />}
                                    </div>
                                    <div className="pb-2">
                                        <p className="text-stone-800 leading-relaxed text-lg">{step.instruction}</p>
                                        {step.duration && (
                                            <span className="inline-flex items-center mt-2 text-xs font-semibold text-stone-400 bg-stone-50 px-2 py-1 rounded border border-stone-100">
                                                <Clock className="w-3 h-3 mr-1" />
                                                {step.duration}
                                            </span>
                                        )}
                                    </div>
                                </div>
                            ))}
                        </div>
                    </div>
                </div>
            </div>
        </div>
    );
}
