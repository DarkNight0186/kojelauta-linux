// A tiny Unity: objects with parents, components and a clock, enough to run the mod outside the game.
using System;
using System.Collections.Generic;

namespace UnityEngine
{
    public class Object
    {
        public virtual string name { get; set; }
        public static implicit operator bool(Object o) { return !ReferenceEquals(o, null); }
        public static bool operator ==(Object a, Object b) { return ReferenceEquals(a, b); }
        public static bool operator !=(Object a, Object b) { return !ReferenceEquals(a, b); }
        public override bool Equals(object o) { return ReferenceEquals(this, o); }
        public override int GetHashCode() { return 1; }
    }

    public class Component : Object
    {
        internal GameObject owner;
        public GameObject gameObject { get { return owner; } }
        public Transform transform { get { return owner.transform; } }
        public override string name { get { return owner.name; } set { } }
        public Component GetComponent(string type) { return owner.GetComponent(type); }
    }

    public class Behaviour : Component { }
    public class MonoBehaviour : Behaviour { }

    public class Transform : Component
    {
        Transform up;
        public Transform parent
        {
            get { return up; }
            set
            {
                if (up != null) up.owner.children.Remove(owner);
                up = value;
                if (up != null) up.owner.children.Add(owner);
            }
        }
        public Transform root { get { Transform t = this; while (t.up != null) t = t.up; return t; } }
    }

    public class Rigidbody : Component { public Vector3 velocity { get; set; } }

    public struct Vector3
    {
        public float x, y, z;
        public float magnitude { get { return (float)Math.Sqrt(x * x + y * y + z * z); } }
    }

    public sealed class GameObject : Object
    {
        static readonly Dictionary<string, GameObject> all = new Dictionary<string, GameObject>();
        internal readonly List<GameObject> children = new List<GameObject>();
        readonly List<Component> components = new List<Component>();
        readonly Transform place = new Transform();

        public GameObject(string name, GameObject parent)
        {
            this.name = name;
            place.owner = this;
            if (parent != null) place.parent = parent.transform;
            all[name] = this;
        }

        public Transform transform { get { return place; } }
        public bool activeInHierarchy { get { return true; } }
        public static GameObject Find(string name) { GameObject o; return all.TryGetValue(name, out o) ? o : null; }
        public T Add<T>() where T : Component, new() { T c = new T(); c.owner = this; components.Add(c); return c; }
        public Component GetComponent(string type) { return components.Find(c => c.GetType().Name == type); }
        public T[] GetComponentsInChildren<T>(bool inactive) { List<T> found = new List<T>(); Collect(found); return found.ToArray(); }
        void Collect<T>(List<T> found)
        {
            foreach (object c in components) if (c is T) found.Add((T)c);
            foreach (GameObject child in children) child.Collect(found);
        }
    }

    public class Time { public static float now; public static float realtimeSinceStartup { get { return now; } } }
}
