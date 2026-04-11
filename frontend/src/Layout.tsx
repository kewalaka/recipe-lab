import { useState } from 'react';
import { Link, Outlet } from 'react-router-dom';
import { ChefHat, BookOpen, FlaskConical, Settings, Menu } from 'lucide-react';
import { cn } from './utils';

export default function Layout() {
    const [isSidebarOpen, setSidebarOpen] = useState(false);

    const navItems = [
        { icon: BookOpen, label: 'Recipes', path: '/' },
        { icon: FlaskConical, label: 'Experiments', path: '/experiments' },
        { icon: Settings, label: 'Settings', path: '/settings' },
    ];

    return (
        <div className="flex h-screen bg-stone-50 text-stone-900 font-sans">
            {/* Mobile Sidebar Overlay */}
            {isSidebarOpen && (
                <div
                    className="fixed inset-0 bg-black/20 z-20 lg:hidden"
                    onClick={() => setSidebarOpen(false)}
                />
            )}

            {/* Sidebar */}
            <aside className={cn(
                "fixed inset-y-0 left-0 z-30 w-64 bg-white border-r border-stone-200 transform transition-transform duration-200 lg:translate-x-0 lg:static",
                isSidebarOpen ? "translate-x-0" : "-translate-x-full"
            )}>
                <div className="h-16 flex items-center px-6 border-b border-stone-100">
                    <ChefHat className="w-6 h-6 text-orange-500 mr-2" />
                    <span className="font-bold text-xl tracking-tight text-stone-800">RecipeLab</span>
                </div>

                <nav className="p-4 space-y-1">
                    {navItems.map((item) => (
                        <Link
                            key={item.path}
                            to={item.path}
                            className="flex items-center px-4 py-3 text-stone-600 rounded-lg hover:bg-stone-50 hover:text-orange-600 transition-colors"
                            onClick={() => setSidebarOpen(false)}
                        >
                            <item.icon className="w-5 h-5 mr-3" />
                            <span className="font-medium">{item.label}</span>
                        </Link>
                    ))}
                </nav>
            </aside>

            {/* Main Content */}
            <main className="flex-1 flex flex-col min-w-0 overflow-hidden">
                {/* Mobile Header */}
                <div className="lg:hidden h-16 flex items-center px-4 border-b border-stone-200 bg-white">
                    <button onClick={() => setSidebarOpen(true)} className="p-2 -ml-2 text-stone-600">
                        <Menu className="w-6 h-6" />
                    </button>
                    <span className="ml-2 font-bold text-lg">RecipeLab</span>
                </div>

                <div className="flex-1 overflow-auto p-4 lg:p-8">
                    <Outlet />
                </div>
            </main>
        </div>
    );
}
