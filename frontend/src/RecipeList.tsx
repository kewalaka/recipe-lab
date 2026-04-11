import { useQuery } from '@tanstack/react-query';
import { api } from './api';
import type { Recipe } from './types';
import { Plus, GitFork } from 'lucide-react';
import { Link } from 'react-router-dom';

export default function RecipeList() {
    const { data, isLoading } = useQuery({
        queryKey: ['recipes'],
        queryFn: async () => {
            const res = await api.get<{ recipes: Recipe[] }>('/recipes');
            return res.data.recipes || [];
        },
    });

    if (isLoading) return <div className="p-8 text-center text-stone-500">Loading recipes...</div>;

    return (
        <div className="max-w-5xl mx-auto">
            <div className="flex justify-between items-center mb-8">
                <div>
                    <h1 className="text-3xl font-bold text-stone-900">Your Recipes</h1>
                    <p className="text-stone-500 mt-1">Manage your culinary collection</p>
                </div>
                <button className="flex items-center px-4 py-2 bg-orange-600 text-white rounded-lg hover:bg-orange-700 transition-colors shadow-sm font-medium">
                    <Plus className="w-5 h-5 mr-2" />
                    New Recipe
                </button>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-6">
                {data?.map((recipe) => (
                    <Link
                        key={recipe.id}
                        to={`/recipes/${recipe.id}`}
                        className="group block bg-white rounded-xl border border-stone-200 overflow-hidden hover:shadow-md transition-shadow"
                    >
                        <div className="h-40 bg-stone-100 flex items-center justify-center text-stone-300">
                            {/* Image would go here */}
                            <span className="text-4xl">🥘</span>
                        </div>
                        <div className="p-5">
                            <h3 className="text-lg font-bold text-stone-800 group-hover:text-orange-600 transition-colors">
                                {recipe.title}
                            </h3>
                            <p className="text-stone-500 text-sm mt-2 line-clamp-2">
                                {recipe.summary}
                            </p>

                            <div className="mt-4 flex items-center justify-between text-xs text-stone-400">
                                <span>{recipe.ingredients?.length || 0} ingredients</span>
                                {recipe.parentId && (
                                    <span className="flex items-center text-orange-500 bg-orange-50 px-2 py-1 rounded-full">
                                        <GitFork className="w-3 h-3 mr-1" />
                                        Fork
                                    </span>
                                )}
                            </div>
                        </div>
                    </Link>
                ))}

                {data?.length === 0 && (
                    <div className="col-span-full py-20 text-center text-stone-400">
                        <p>No recipes yet. Start cooking!</p>
                    </div>
                )}
            </div>
        </div>
    );
}
