#include <stdio.h>
/* a comment */
int main(void)
{
	char *s = "hello";	// greet
	return printf("%s %d\n", s, 42) < 0;
}
