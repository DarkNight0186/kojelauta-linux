// Compile-time signatures only. The real UnityEngine.dll ships with the games.
namespace UnityEngine {
  public class Object { public string name { get { return null; } set {} }
    public static implicit operator bool(Object o) { return false; }
    public static bool operator ==(Object a, Object b) { return false; }
    public static bool operator !=(Object a, Object b) { return false; }
    public override bool Equals(object o) { return false; } public override int GetHashCode() { return 0; } }
  public class Component : Object { public Transform transform { get { return null; } } public GameObject gameObject { get { return null; } }
    public Component GetComponent(string t) { return null; } }
  public class Behaviour : Component {}
  public class MonoBehaviour : Behaviour {}
  public class Transform : Component { public Transform parent { get { return null; } set {} } public Transform root { get { return null; } } }
  public class Rigidbody : Component { public Vector3 velocity { get { return default(Vector3); } set {} } }
  public struct Vector3 { public float x, y, z; public float magnitude { get { return 0; } } }
  public sealed class GameObject : Object { public Transform transform { get { return null; } } public bool activeInHierarchy { get { return false; } }
    public static GameObject Find(string n) { return null; }
    public Component GetComponent(string t) { return null; }
    public T[] GetComponentsInChildren<T>(bool inactive) { return null; } }
  public class Time { public static float realtimeSinceStartup { get { return 0; } } }
}
