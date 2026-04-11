export interface Recipe {
    id: string;
    parentId?: string;
    title: string;
    summary: string;
    influences: Link[];
    ingredients: string[];
    method: Step[];
    metadata: any;
    createdAt: string;
    updatedAt: string;
}

export interface Link {
    url: string;
    title: string;
    type: string;
}

export interface Step {
    order: number;
    instruction: string;
    duration?: string;
}

export interface Experiment {
    id: string;
    recipeId: string;
    notes: string;
    changes: any;
    rating: number;
    verdict?: string;
    date: string;
    tags: string[];
}
